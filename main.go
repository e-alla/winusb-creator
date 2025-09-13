package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Structs to parse lsblk JSON output.
type LsblkOutput struct {
	BlockDevices []BlockDevice `json:"blockdevices"`
}
type BlockDevice struct {
	Name  string `json:"name"`
	Size  string `json:"size"`
	Model string `json:"model"`
}

// runCommand executes an external command, prints it, and handle errors.
func runCommand(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	fmt.Printf("\n▶️  Executing: %s %s\n", name, strings.Join(args, " "))
	err := cmd.Run()
	if err != nil {
		return fmt.Errorf("command '%s %s' failed: %w", name, strings.Join(args, " "), err)
	}
	return nil
}

// getPathSize calculates the total size of a file or directory.
func getPathSize(path string) (int64, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	if !fi.IsDir() {
		return fi.Size(), nil
	}

	var size int64
	err = filepath.Walk(path, func(_ string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			size += info.Size()
		}
		return nil
	})
	return size, err
}

// runRsyncWithProgress executes an rsync command and displays a progress bar.
func runRsyncWithProgress(src, dest string, rsyncArgs ...string) error {
	// For single files, the source path needs to be handled differently than directories.
	var totalSize int64
	var finalSrcPath string

	fi, err := os.Stat(src)
	if err != nil {
		return fmt.Errorf("could not stat source: %w", err)
	}

	if fi.IsDir() {
		totalSize, err = getPathSize(src)
		finalSrcPath = src + "/" // rsync needs trailing slash for directory contents
	} else {
		totalSize = fi.Size()
		finalSrcPath = src
	}

	if err != nil {
		return fmt.Errorf("could not calculate source size: %w", err)
	}
	if totalSize == 0 {
		return nil
	}

	args := append(rsyncArgs, finalSrcPath, dest)
	cmd := exec.Command("rsync", args...)

	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed to start rsync: %w", err)
	}

	done := make(chan struct{})
	go func() {
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				currentSize, _ := getPathSize(dest)
				percent := float64(currentSize) / float64(totalSize) * 100
				printProgressBar(int(percent))
			}
		}
	}()

	err = cmd.Wait()
	close(done)

	if err != nil {
		fmt.Println()
		return fmt.Errorf("rsync process failed: %w", err)
	}

	printProgressBar(100)
	fmt.Println()
	return nil
}

// printProgressBar draws a single-line progress bar.
func printProgressBar(percent int) {
	const width = 50
	numChars := (percent * width) / 100
	bar := strings.Repeat("█", numChars) + strings.Repeat(" ", width-numChars)
	fmt.Printf("\r[%s] %3d%%", bar, percent)
}

// checkDependencies verifies that all required external tools are installed.
func checkDependencies(deps ...string) error {
	var missingDeps []string
	for _, dep := range deps {
		if _, err := exec.LookPath(dep); err != nil {
			missingDeps = append(missingDeps, dep)
		}
	}
	if len(missingDeps) > 0 {
		return fmt.Errorf("missing required dependencies: %s. Please install them and try again", strings.Join(missingDeps, ", "))
	}
	return nil
}

// unmountDevice unmounts all partitions on a given device.
func unmountDevice(devicePath string) error {
	fmt.Println("\n[Step 1/5] Unmounting existing partitions...")
	out, err := exec.Command("lsblk", "-n", "-o", "NAME", devicePath).Output()
	if err != nil {
		return fmt.Errorf("failed to list partitions on %s: %w", devicePath, err)
	}
	scanner := bufio.NewScanner(strings.NewReader(string(out)))
	for scanner.Scan() {
		partName := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(partName, filepath.Base(devicePath)) && partName != filepath.Base(devicePath) {
			_ = exec.Command("umount", "/dev/"+partName).Run()
		}
	}
	return nil
}

// partitionAndFormat creates the dual-partition layout and formats the partitions.
func partitionAndFormat(devicePath string) (string, string, error) {
	fmt.Println("\n[Step 2/5] Wiping partition table and creating new layout...")
	if err := runCommand("parted", "--script", devicePath, "mklabel", "gpt"); err != nil {
		return "", "", err
	}
	if err := runCommand("parted", "--script", devicePath, "mkpart", "primary", "fat32", "1MiB", "1025MiB"); err != nil {
		return "", "", err
	}
	if err := runCommand("parted", "--script", devicePath, "mkpart", "primary", "ntfs", "1025MiB", "100%"); err != nil {
		return "", "", err
	}
	if err := runCommand("parted", "--script", devicePath, "set", "1", "boot", "on"); err != nil {
		return "", "", err
	}
	if err := runCommand("parted", "--script", devicePath, "set", "1", "esp", "on"); err != nil {
		return "", "", err
	}
	if err := runCommand("sleep", "3"); err != nil {
		return "", "", err
	}

	fmt.Println("\n[Step 3/5] Formatting partitions...")
	p1Path := devicePath + "1"
	p2Path := devicePath + "2"
	if _, err := os.Stat(p1Path); os.IsNotExist(err) {
		p1Path, p2Path = devicePath+"p1", devicePath+"p2"
		if _, err2 := os.Stat(p1Path); os.IsNotExist(err2) {
			return "", "", fmt.Errorf("could not find partition %s1 or %sp1", devicePath, devicePath)
		}
	}

	if err := runCommand("mkfs.fat", "-F32", p1Path); err != nil {
		return "", "", err
	}
	if err := runCommand("mkfs.ntfs", "-f", "-L", "Windows", p2Path); err != nil {
		return "", "", err
	}
	return p1Path, p2Path, nil
}

// copyData mounts devices and copies files, detecting install.wim vs install.esd.
func copyData(isoPath, p1Path, p2Path string) error {
	fmt.Println("\n[Step 4/5] Copying files...")
	isoMountPoint, err := os.MkdirTemp("", "winusb-iso-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(isoMountPoint)

	fat32MountPoint, err := os.MkdirTemp("", "winusb-fat32-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(fat32MountPoint)

	ntfsMountPoint, err := os.MkdirTemp("", "winusb-ntfs-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(ntfsMountPoint)

	defer func() {
		if err := exec.Command("umount", isoMountPoint).Run(); err != nil {
			log.Printf("Warning: failed to unmount %s: %v", isoMountPoint, err)
		}
		if err := exec.Command("umount", fat32MountPoint).Run(); err != nil {
			log.Printf("Warning: failed to unmount %s: %v", fat32MountPoint, err)
		}
		if err := exec.Command("umount", ntfsMountPoint).Run(); err != nil {
			log.Printf("Warning: failed to unmount %s: %v", ntfsMountPoint, err)
		}
	}()

	if err := runCommand("mount", "-o", "loop", isoPath, isoMountPoint); err != nil {
		return err
	}
	if err := runCommand("mount", p1Path, fat32MountPoint); err != nil {
		return err
	}
	if err := runCommand("mount", p2Path, ntfsMountPoint); err != nil {
		return err
	}

	installFile := ""
	if _, err := os.Stat(filepath.Join(isoMountPoint, "sources", "install.wim")); err == nil {
		installFile = "install.wim"
	} else if _, err := os.Stat(filepath.Join(isoMountPoint, "sources", "install.esd")); err == nil {
		installFile = "install.esd"
	} else {
		return errors.New("could not find install.wim or install.esd in ISO sources")
	}
	fmt.Printf("\n✅ Detected installation file: %s\n", installFile)

	fmt.Println("\nCopying boot files to FAT32 partition...")
	if err := runRsyncWithProgress(isoMountPoint, fat32MountPoint, "-rltvh", fmt.Sprintf("--exclude=/sources/%s", installFile)); err != nil {
		return err
	}

	fmt.Printf("\nCopying large installation file (%s) to NTFS partition...\n", installFile)
	if err := os.MkdirAll(filepath.Join(ntfsMountPoint, "sources"), 0755); err != nil {
		return err
	}
	srcFile := filepath.Join(isoMountPoint, "sources", installFile)
	destDir := filepath.Join(ntfsMountPoint, "sources")
	// Use simpler rsync flags (-h for human-readable) for the large file to avoid attribute errors.
	if err := runRsyncWithProgress(srcFile, destDir, "-h"); err != nil {
		return err
	}

	return nil
}

// listDevices and confirmAction are unchanged.
func listDevices() ([]BlockDevice, error) {
	fmt.Println("🔎 Searching for available storage devices...")
	out, err := exec.Command("lsblk", "--json", "-o", "NAME,SIZE,MODEL", "-d").Output()
	if err != nil {
		return nil, fmt.Errorf("failed to list block devices with lsblk: %w. Is it installed?", err)
	}

	var lsblkData LsblkOutput
	if err := json.Unmarshal(out, &lsblkData); err != nil {
		return nil, fmt.Errorf("failed to parse lsblk JSON output: %w", err)
	}

	fmt.Println("✅ Found the following devices:")
	fmt.Println("--------------------------------------------------")
	for _, device := range lsblkData.BlockDevices {
		if device.Model != "" {
			fmt.Printf("   Device: /dev/%s | Size: %s | Model: %s\n", device.Name, device.Size, device.Model)
		}
	}
	fmt.Println("--------------------------------------------------")
	return lsblkData.BlockDevices, nil
}

func confirmAction(devicePath string, devices []BlockDevice) bool {
	var deviceModel string
	for _, d := range devices {
		if "/dev/"+d.Name == devicePath {
			deviceModel = fmt.Sprintf("%s (%s)", d.Model, d.Size)
			break
		}
	}
	if deviceModel == "" {
		deviceModel = "Unknown model"
	}

	fmt.Println("\n‼️  WARNING: THIS IS A DESTRUCTIVE OPERATION. ‼️")
	fmt.Printf("You have selected device: %s [%s]\n", devicePath, deviceModel)
	fmt.Println("ALL DATA ON THIS DEVICE WILL BE PERMANENTLY ERASED.")
	fmt.Print("To confirm, please type 'yes' and press Enter: ")

	reader := bufio.NewReader(os.Stdin)
	input, _ := reader.ReadString('\n')

	return strings.TrimSpace(input) == "yes"
}

func main() {
	dependencies := []string{"lsblk", "parted", "mkfs.fat", "mkfs.ntfs", "rsync", "mount"}
	if err := checkDependencies(dependencies...); err != nil {
		log.Fatal(err)
	}

	if os.Geteuid() != 0 {
		log.Fatal("This program must be run as root (or with sudo) to access disk devices.")
	}

	isoFlag := flag.String("iso", "", "Required: Path to the Windows ISO file.")
	deviceFlag := flag.String("device", "", "Required: Path to the target USB device (e.g., /dev/sdb).")
	flag.Parse()

	if *isoFlag == "" || *deviceFlag == "" {
		flag.Usage()
		os.Exit(1)
	}
	if _, err := os.Stat(*isoFlag); os.IsNotExist(err) {
		log.Fatalf("Error: ISO file not found at %s", *isoFlag)
	}
	if !strings.HasPrefix(*deviceFlag, "/dev/") || strings.ContainsAny(strings.TrimPrefix(*deviceFlag, "/dev/"), "0123456789") {
		log.Fatalf("Error: Device path must be a whole disk (e.g., /dev/sdb), not a partition (e.g., /dev/sdb1).")
	}

	devices, err := listDevices()
	if err != nil {
		log.Fatalf("Could not get device list: %v", err)
	}
	if !confirmAction(*deviceFlag, devices) {
		fmt.Println("🛑 Aborted by user.")
		os.Exit(0)
	}

	fmt.Printf("🔥 Starting UEFI-compatible creation process for %s\n", *deviceFlag)
	if err := unmountDevice(*deviceFlag); err != nil {
		log.Fatalf("\n❌ An error occurred during unmount: %v", err)
	}
	p1Path, p2Path, err := partitionAndFormat(*deviceFlag)
	if err != nil {
		log.Fatalf("\n❌ An error occurred during partitioning/formatting: %v", err)
	}
	if err := copyData(*isoFlag, p1Path, p2Path); err != nil {
		log.Fatalf("\n❌ An error occurred during file copy: %v", err)
	}

	fmt.Println("\n[Step 5/5] Finalizing...")
	fmt.Println("\n🎉 Success! Your Windows bootable USB has been created.")
	fmt.Println("You can now eject the drive and use it to install Windows.")
}
