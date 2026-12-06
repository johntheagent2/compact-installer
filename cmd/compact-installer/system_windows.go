package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/johntheagent2/compact-installer/internal/installer"
)

type system struct{}

func newSystem() installer.System { return system{} }

func (system) Disks() ([]installer.Disk, error) {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil, err
	}
	var disks []installer.Disk
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		rootPtr, _ := windows.UTF16PtrFromString(root)
		if windows.GetDriveType(rootPtr) != windows.DRIVE_FIXED {
			continue
		}
		d := installer.Disk{Root: root}
		var label [windows.MAX_PATH + 1]uint16
		if windows.GetVolumeInformation(rootPtr, &label[0], uint32(len(label)), nil, nil, nil, nil, 0) == nil {
			d.Label = windows.UTF16ToString(label[:])
		}
		var free, total, totalFree uint64
		if windows.GetDiskFreeSpaceEx(rootPtr, &free, &total, &totalFree) == nil {
			d.FreeBytes = free
		}
		disks = append(disks, d)
	}
	sort.Slice(disks, func(a, b int) bool { return disks[a].Root < disks[b].Root })
	return disks, nil
}

func (system) OS() (installer.OSInfo, error) {
	v := windows.RtlGetVersion()
	info := installer.OSInfo{Build: int(v.BuildNumber), ProductType: int(v.ProductType), NativeArch: "other"}
	var process, native uint16
	if err := windows.IsWow64Process2(windows.CurrentProcess(), &process, &native); err == nil {
		switch native {
		case 0x8664:
			info.NativeArch = "amd64"
		case 0xAA64:
			info.NativeArch = "arm64"
		case 0x14c:
			info.NativeArch = "386"
		}
	}
	return info, nil
}

func (system) OwnsConsole() bool {
	proc := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetConsoleProcessList")
	var ids [4]uint32
	n, _, _ := proc.Call(uintptr(unsafe.Pointer(&ids[0])), uintptr(len(ids)))
	return n == 1
}

func (system) Interactive() bool {
	for _, h := range []windows.Handle{windows.Handle(os.Stdin.Fd()), windows.Handle(os.Stdout.Fd())} {
		var mode uint32
		if windows.GetConsoleMode(h, &mode) != nil {
			return false
		}
	}
	return true
}

func (system) WinGetCandidates() []string {
	var out []string
	add := func(p string) {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			out = append(out, p)
		}
	}
	if p, err := lookPath("winget.exe"); err == nil {
		add(p)
	}
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		add(filepath.Join(local, `Microsoft\WindowsApps\winget.exe`))
	}
	for _, dir := range appInstallerFolders() {
		add(filepath.Join(dir, "winget.exe"))
	}
	return out
}

func lookPath(name string) (string, error) {
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		p := filepath.Join(dir, name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	return "", os.ErrNotExist
}

// appInstallerFolders reads the install folders of the App Installer package from the
// package repository in the registry (the same data Get-AppxPackage reports).
func appInstallerFolders() []string {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Classes\Local Settings\Software\Microsoft\Windows\CurrentVersion\AppModel\Repository\Packages`, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil
	}
	defer k.Close()
	names, _ := k.ReadSubKeyNames(-1)
	var folders []string
	for _, n := range names {
		if !strings.HasPrefix(n, "Microsoft.DesktopAppInstaller_") || !strings.HasSuffix(n, "_8wekyb3d8bbwe") {
			continue
		}
		sub, err := registry.OpenKey(k, n, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		if root, _, err := sub.GetStringValue("PackageRootFolder"); err == nil {
			folders = append(folders, root)
		}
		sub.Close()
	}
	sort.Sort(sort.Reverse(sort.StringSlice(folders)))
	return folders
}

func machineAndUserPath() (string, string) {
	read := func(root registry.Key, path string) string {
		k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
		if err != nil {
			return ""
		}
		defer k.Close()
		v, _, err := k.GetStringValue("Path")
		if err != nil {
			return ""
		}
		expanded, err := registry.ExpandString(v)
		if err != nil {
			return v
		}
		return expanded
	}
	return read(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`),
		read(registry.CURRENT_USER, `Environment`)
}
