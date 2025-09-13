Linux Windows USB Creator (winusb-creator)

A simple, robust, and reliable command-line tool for creating a bootable Windows 11 USB drive from an ISO file on a Linux system. This application automates the entire process, correctly handling the complexities of UEFI booting and the FAT32 file size limit.

Say goodbye to manual partitioning and dd command errors. This is the Go-powered, dd-free way to make a Windows 11 installer on Ubuntu and other Linux distributions.
## Key Features

    UEFI & GPT Compatible: Creates the correct dual-partition GPT scheme required by modern PCs.

    Handles Large Files: Automatically splits files, placing the oversized install.wim or install.esd on an NTFS partition, bypassing the 4GB FAT32 limit.

    Safety First: Includes interactive checks to list devices and confirm your selection before erasing any data.

    Standalone Binary: The Go application compiles to a single binary with no runtime dependencies on Go itself.

    User-Friendly Progress Bar: A clean, single-line progress bar shows the status of large file copy operations.

    Automatic File Detection: Intelligently finds whether your ISO uses install.wim or install.esd.

    Dependency Check: Verifies that required system tools like parted and rsync are installed before starting.

## The Problem It Solves

Creating a bootable Windows 11 USB on Linux can be surprisingly difficult. Common issues include:

    The 4GB File Limit: The Windows ISO contains install.wim or install.esd, which is larger than the 4GB maximum file size of the FAT32 filesystem, the standard for bootable drives.

    UEFI Requirements: Modern motherboards require a specific GPT partition scheme with a bootable EFI partition. Simply using dd to copy the ISO often fails.

This tool automates the best-practice solution: creating a small FAT32 partition for the bootloader and a large NTFS partition for the installation files.
## System Requirements

This program relies on a few standard Linux command-line utilities. Before you begin, make sure they are installed.

For Ubuntu and other Debian-based systems:

sudo apt-get update
sudo apt-get install parted rsync dosfstools ntfs-3g

## Installation

You can either build the application from source or download a pre-compiled binary.
Method 1: Build from Source (Recommended)

    Clone the repository:

    git clone [https://github.com/your-username/winusb-creator.git](https://github.com/your-username/winusb-creator.git)
    cd winusb-creator

    Create the Go module file:

    go mod init winusb-creator

    Build the binary:

    go build -o winusb-creator

    Install it system-wide (optional but recommended):

    sudo mv winusb-creator /usr/local/bin/

Method 2: Download a Pre-compiled Binary

    Go to the Releases page of this repository.

    Download the latest winusb-creator binary for your architecture (e.g., winusb-creator-linux-amd64).

    Make the file executable and move it into your path:

    chmod +x winusb-creator-linux-amd64
    sudo mv winusb-creator-linux-amd64 /usr/local/bin/winusb-creator

## Usage

The application requires two flags: the path to your Windows ISO and the path to your target USB device.

Important: Always run the command with sudo as it needs root permissions to write to disk devices.

    Identify your USB device. Run lsblk to see a list of your storage devices and find the correct one (e.g., /dev/sdb). Be very careful not to select your main system drive.

    Run the command:

    sudo winusb-creator --iso /path/to/your/windows11.iso --device /dev/sdb

The program will list the devices it found, ask for a final confirmation, and then begin the creation process.
## How It Works

The application performs the following steps:

    Unmounts any existing partitions on the target device.

    Creates a new GPT partition table.

    Creates two primary partitions:

        A 1GB FAT32 partition, flagged as boot and esp.

        An NTFS partition that uses the remaining disk space.

    Mounts the Windows ISO and the two new USB partitions to temporary directories.

    Copies all files from the ISO to the FAT32 partition, excluding the large install.wim/.esd file.

    Copies only the large install.wim/.esd file to the NTFS partition.

    Unmounts all partitions and temporary directories.

## Contributing

Contributions are welcome! If you have a suggestion or find a bug, please feel free to:

    Open an issue to discuss the change.

    Fork the repository, create a new branch, and submit a pull request.

## License

This project is licensed under the MIT License. See the LICENSE file for details.