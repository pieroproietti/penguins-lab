package config

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// VMConfPath returns the canonical `<data_dir>/qemu-server/<vmid>.conf` path
// (preferring the unpadded file such as `1.conf` if it already exists on disk).
func VMConfPath(paths Paths, vmid int) string {
	baseDir := paths.QemuServerDir
	if baseDir == "" && paths.LabDir != "" {
		baseDir = filepath.Join(paths.LabDir, "qemu-server")
	}
	plain := filepath.Join(baseDir, strconv.Itoa(vmid)+".conf")
	if isRegularFile(plain) {
		return plain
	}
	padded := filepath.Join(baseDir, FormatVMID(vmid)+".conf")
	if isRegularFile(padded) {
		return padded
	}
	return plain
}

// VMStorageDir returns the `<data_dir>/vms/<vmid>` directory for `.qcow2` disks and `nvram.fd`
// (also recognizing the `%02d` padded directory if already present on disk for VMIDs 1–9).
func VMStorageDir(paths Paths, vmid int) string {
	plain := filepath.Join(paths.VMsDir, strconv.Itoa(vmid))
	if isExistingDir(plain) {
		return plain
	}
	padded := filepath.Join(paths.VMsDir, FormatVMID(vmid))
	if isExistingDir(padded) {
		return padded
	}
	return plain
}

// ParseMemoryMB converts a Proxmox/QEMU-style RAM value ("4096", "4G", "512M", "4096M") to integer MiB.
func ParseMemoryMB(raw string) (int, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, fmt.Errorf("empty memory value")
	}
	upper := strings.ToUpper(s)
	for _, suffix := range []struct {
		tok string
		mul int
	}{
		{"GIB", 1024},
		{"GB", 1024},
		{"G", 1024},
		{"MIB", 1},
		{"MB", 1},
		{"M", 1},
		{"TIB", 1024 * 1024},
		{"TB", 1024 * 1024},
		{"T", 1024 * 1024},
	} {
		if strings.HasSuffix(upper, suffix.tok) {
			numPart := strings.TrimSpace(upper[:len(upper)-len(suffix.tok)])
			n, err := strconv.Atoi(numPart)
			if err != nil || n <= 0 {
				return 0, fmt.Errorf("invalid memory value %q", raw)
			}
			return n * suffix.mul, nil
		}
	}
	if strings.HasSuffix(upper, "KIB") || strings.HasSuffix(upper, "KB") || strings.HasSuffix(upper, "K") {
		numPart := strings.TrimRight(upper, "KIB")
		n, err := strconv.Atoi(strings.TrimSpace(numPart))
		if err != nil || n <= 0 {
			return 0, fmt.Errorf("invalid memory value %q", raw)
		}
		mb := n / 1024
		if mb <= 0 {
			mb = 1
		}
		return mb, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("invalid memory value %q", raw)
	}
	return n, nil
}

// FormatMemoryHuman formats a memory size in MiB as a compact QEMU string ("4G", "512M").
func FormatMemoryHuman(mb int) string {
	if mb <= 0 {
		return DefaultRAM
	}
	if mb >= 1024 && mb%1024 == 0 {
		return fmt.Sprintf("%dG", mb/1024)
	}
	return fmt.Sprintf("%dM", mb)
}

// ParseDiskSizeBytes converts a QEMU/Proxmox disk size string ("16G", "48G", "512M", "1T") to bytes.
func ParseDiskSizeBytes(raw string) (int64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, fmt.Errorf("empty disk size")
	}
	upper := strings.ToUpper(s)
	for _, suffix := range []struct {
		tok string
		mul int64
	}{
		{"TIB", 1024 * 1024 * 1024 * 1024},
		{"TB", 1024 * 1024 * 1024 * 1024},
		{"T", 1024 * 1024 * 1024 * 1024},
		{"GIB", 1024 * 1024 * 1024},
		{"GB", 1024 * 1024 * 1024},
		{"G", 1024 * 1024 * 1024},
		{"MIB", 1024 * 1024},
		{"MB", 1024 * 1024},
		{"M", 1024 * 1024},
		{"KIB", 1024},
		{"KB", 1024},
		{"K", 1024},
		{"B", 1},
	} {
		if strings.HasSuffix(upper, suffix.tok) {
			numPart := strings.TrimSpace(upper[:len(upper)-len(suffix.tok)])
			n, err := strconv.ParseInt(numPart, 10, 64)
			if err != nil || n <= 0 {
				return 0, fmt.Errorf("invalid disk size %q", raw)
			}
			return n * suffix.mul, nil
		}
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("invalid disk size %q", raw)
	}
	return n, nil
}

// DefaultVMName returns the default Proxmox-style VM name ("vm-<vmid>") when none is specified.
func DefaultVMName(vmid int) string {
	return fmt.Sprintf("vm-%s", FormatVMID(vmid))
}

// FormatPVEConf serializes VMConfig into Proxmox VE `<vmid>.conf` (`key: value`) format,
// sorting keys alphabetically for clean, deterministic diffs.
func FormatPVEConf(cfg VMConfig) (string, error) {
	if err := ValidateVMID(cfg.VMID); err != nil {
		return "", err
	}
	profile := strings.TrimSpace(cfg.Profile)
	if profile == "" {
		profile = DefaultVMName(cfg.VMID)
	}
	if err := ValidateProfile(profile); err != nil {
		return "", err
	}
	arch := NormalizeArch(cfg.Arch)
	if arch == "" {
		return "", fmt.Errorf("missing architecture for VM %d", cfg.VMID)
	}

	sockets := cfg.Sockets
	if sockets <= 0 {
		sockets = 1
	}
	cores := cfg.Cores
	if cfg.SMP > 0 {
		if cores <= 0 || cores*sockets != cfg.SMP {
			if sockets > 1 && cfg.SMP%sockets == 0 {
				cores = cfg.SMP / sockets
			} else {
				sockets = 1
				cores = cfg.SMP
			}
		}
	}
	if cores <= 0 {
		cores = DefaultSMP
	}

	memMB := cfg.MemoryMB
	if strings.TrimSpace(cfg.RAM) != "" {
		if parsed, err := ParseMemoryMB(cfg.RAM); err == nil && parsed > 0 {
			memMB = parsed
		}
	}
	if memMB <= 0 {
		memMB, _ = ParseMemoryMB(DefaultRAM)
		if memMB <= 0 {
			memMB = 4096
		}
	}

	bios := strings.TrimSpace(cfg.Bios)
	if bios == "" {
		bios = "ovmf"
	}
	boot := strings.TrimSpace(cfg.Boot)
	if boot == "" {
		boot = "order=ide2;scsi0"
	}
	cpuModel := strings.TrimSpace(cfg.CPU)
	if cpuModel == "" {
		cpuModel = DefaultPVECPU(arch)
	}

	iso := strings.TrimSpace(cfg.ISO)
	ide2 := "none,media=cdrom"
	if iso != "" && iso != "none" {
		ide2 = fmt.Sprintf("%s,media=cdrom", iso)
	}

	diskSize := strings.TrimSpace(cfg.DiskSize)
	if diskSize == "" {
		diskSize = DefaultDiskSize
	}
	diskVol := strings.TrimSpace(cfg.DiskVol)
	if diskVol == "" {
		diskVol = fmt.Sprintf("vms/%d/disk.qcow2", cfg.VMID)
	}
	scsi0 := fmt.Sprintf("%s,size=%s", diskVol, diskSize)

	scsihw := strings.TrimSpace(cfg.SCSIHW)
	if scsihw == "" {
		scsihw = "virtio-scsi-pci"
	}
	net0 := strings.TrimSpace(cfg.Net0)
	if net0 == "" {
		net0 = "virtio,mode=user"
	}
	ostype := strings.TrimSpace(cfg.OSType)
	if ostype == "" {
		ostype = "l26"
	}
	vga := formatPVEVGA(cfg.VGA, cfg.DisplayDevice)

	kv := make(map[string]string, 18)
	for k, v := range cfg.ExtraConf {
		cleanK := strings.ToLower(strings.TrimSpace(k))
		cleanV := strings.TrimSpace(v)
		if cleanK != "" && cleanV != "" {
			kv[cleanK] = cleanV
		}
	}

	kv["arch"] = arch
	kv["bios"] = bios
	kv["boot"] = boot
	kv["cores"] = strconv.Itoa(cores)
	kv["cpu"] = cpuModel
	kv["ide2"] = ide2
	kv["memory"] = strconv.Itoa(memMB)
	kv["name"] = profile
	kv["net0"] = net0
	kv["ostype"] = ostype
	kv["scsi0"] = scsi0
	kv["scsihw"] = scsihw
	kv["sockets"] = strconv.Itoa(sockets)
	kv["vga"] = vga

	// Optional local port/parameter fields only when differing from <vmid>-derived defaults.
	if cfg.SSHPort > 0 && cfg.SSHPort != DefaultSSHPort(cfg.VMID) {
		kv["ssh_port"] = strconv.Itoa(cfg.SSHPort)
	} else {
		delete(kv, "ssh_port")
	}
	if cfg.SpicePort > 0 && cfg.SpicePort != DefaultSpicePort(cfg.VMID) {
		kv["spice_port"] = strconv.Itoa(cfg.SpicePort)
	} else {
		delete(kv, "spice_port")
	}
	if u := strings.TrimSpace(cfg.SSHUser); u != "" && u != DefaultSSHUser {
		kv["ssh_user"] = u
	} else {
		delete(kv, "ssh_user")
	}
	if b := strings.TrimSpace(cfg.SSHBind); b != "" && b != DefaultSSHBind {
		kv["ssh_bind"] = b
	} else {
		delete(kv, "ssh_bind")
	}
	if sh := strings.TrimSpace(cfg.SpiceHost); sh != "" && sh != DefaultSpiceHost {
		kv["spice_host"] = sh
	} else {
		delete(kv, "spice_host")
	}
	if km := strings.TrimSpace(cfg.Keymap); km != "" && km != DefaultKeymap {
		kv["keymap"] = km
	} else {
		delete(kv, "keymap")
	}
	if dr := strings.TrimSpace(cfg.DisplayRes); dr != "" && dr != DefaultDisplayRes {
		kv["display_res"] = dr
	} else {
		delete(kv, "display_res")
	}

	keys := make([]string, 0, len(kv))
	for k := range kv {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var sb strings.Builder
	for _, k := range keys {
		sb.WriteString(k)
		sb.WriteString(": ")
		sb.WriteString(kv[k])
		sb.WriteByte('\n')
	}
	return sb.String(), nil
}

// ParsePVEConf parses a Proxmox VE-format `<vmid>.conf` file (`key: value`),
// ignoring blank lines, `#` comments, and any `[...]` snapshot/pending sections.
func ParsePVEConf(vmid int, data []byte) (VMConfig, error) {
	if err := ValidateVMID(vmid); err != nil {
		return VMConfig{}, err
	}

	cfg := VMConfig{
		VMID:      vmid,
		ExtraConf: make(map[string]string),
	}

	lines := strings.Split(string(data), "\n")
	for lineNo, rawLine := range lines {
		line := strings.TrimRight(rawLine, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			break
		}
		rawKey, rawVal, ok := strings.Cut(line, ":")
		if !ok {
			return VMConfig{}, fmt.Errorf("invalid line %d in %d.conf (expected 'key: value'): %q", lineNo+1, vmid, trimmed)
		}
		key := strings.ToLower(strings.TrimSpace(rawKey))
		val := strings.TrimSpace(rawVal)
		if key == "" {
			return VMConfig{}, fmt.Errorf("empty key on line %d in %d.conf", lineNo+1, vmid)
		}

		switch key {
		case "arch":
			cfg.Arch = NormalizeArch(val)
		case "name":
			cfg.Profile = val
		case "cores":
			n, err := strconv.Atoi(val)
			if err != nil || n <= 0 {
				return VMConfig{}, fmt.Errorf("invalid cores %q in %d.conf", val, vmid)
			}
			cfg.Cores = n
		case "sockets":
			n, err := strconv.Atoi(val)
			if err != nil || n <= 0 {
				return VMConfig{}, fmt.Errorf("invalid sockets %q in %d.conf", val, vmid)
			}
			cfg.Sockets = n
		case "memory":
			mb, err := ParseMemoryMB(val)
			if err != nil {
				return VMConfig{}, fmt.Errorf("invalid memory %q in %d.conf: %w", val, vmid, err)
			}
			cfg.MemoryMB = mb
			cfg.RAM = FormatMemoryHuman(mb)
		case "cpu":
			cfg.CPU = parsePVECPU(val)
		case "bios":
			cfg.Bios = val
		case "boot":
			cfg.Boot = val
		case "ide2":
			cfg.ISO = parsePVECDROM(val)
		case "scsi0":
			vol, size := parsePVEDisk(val)
			cfg.DiskVol = vol
			if size != "" {
				cfg.DiskSize = size
			}
		case "scsihw":
			cfg.SCSIHW = val
		case "net0":
			cfg.Net0 = val
		case "vga":
			cfg.VGA = val
			cfg.DisplayDevice = mapPVEVGAToDisplayDevice(val)
		case "ostype":
			cfg.OSType = val
		case "ssh_port":
			n, err := strconv.Atoi(val)
			if err != nil || n <= 0 || n > 65535 {
				return VMConfig{}, fmt.Errorf("invalid ssh_port %q in %d.conf", val, vmid)
			}
			cfg.SSHPort = n
		case "spice_port":
			n, err := strconv.Atoi(val)
			if err != nil || n <= 0 || n > 65535 {
				return VMConfig{}, fmt.Errorf("invalid spice_port %q in %d.conf", val, vmid)
			}
			cfg.SpicePort = n
		case "ssh_user":
			cfg.SSHUser = val
		case "ssh_bind":
			cfg.SSHBind = val
		case "spice_host":
			cfg.SpiceHost = val
		case "keymap":
			cfg.Keymap = val
		case "display_res":
			cfg.DisplayRes = val
		default:
			cfg.ExtraConf[key] = val
		}
	}

	if cfg.Arch == "" {
		cfg.Arch = InferArchFromVMID(vmid)
	}
	if cfg.Arch == "" {
		return VMConfig{}, fmt.Errorf("missing 'arch' key in %d.conf", vmid)
	}
	if strings.TrimSpace(cfg.Profile) == "" {
		cfg.Profile = DefaultVMName(vmid)
	}
	if err := ValidateProfile(cfg.Profile); err != nil {
		return VMConfig{}, fmt.Errorf("invalid name %q in %d.conf: %w", cfg.Profile, vmid, err)
	}

	if cfg.Sockets <= 0 {
		cfg.Sockets = 1
	}
	if cfg.Cores <= 0 {
		cfg.Cores = DefaultSMP
	}
	cfg.SMP = cfg.Cores * cfg.Sockets

	ApplyVMDefaults(&cfg)
	if len(cfg.ExtraConf) == 0 {
		cfg.ExtraConf = nil
	}
	return cfg, nil
}

// DefaultPVECPU returns the default CPU model for `<vmid>.conf` based on the architecture.
func DefaultPVECPU(arch string) string {
	switch NormalizeArch(arch) {
	case "amd64":
		return "host"
	case "arm64":
		return "cortex-a72"
	case "loong64":
		return "la464"
	case "riscv64":
		return "rv64"
	default:
		return "max"
	}
}

// InferArchFromVMID returns the default architecture for a VMID in the 10–49 architecture ranges,
// or an empty string if the VMID falls outside a dedicated architecture range.
func InferArchFromVMID(vmid int) string {
	switch {
	case vmid >= 10 && vmid <= 19:
		return "amd64"
	case vmid >= 20 && vmid <= 29:
		return "arm64"
	case vmid >= 30 && vmid <= 39:
		return "loong64"
	case vmid >= 40 && vmid <= 49:
		return "riscv64"
	default:
		return ""
	}
}

func parsePVECPU(raw string) string {
	parts := strings.Split(strings.TrimSpace(raw), ",")
	if len(parts) == 0 {
		return ""
	}
	first := strings.TrimSpace(parts[0])
	if after, ok := strings.CutPrefix(first, "cputype="); ok {
		return strings.TrimSpace(after)
	}
	return first
}

func parsePVECDROM(raw string) string {
	parts := strings.Split(strings.TrimSpace(raw), ",")
	if len(parts) == 0 {
		return ""
	}
	vol := strings.TrimSpace(parts[0])
	if vol == "" || strings.EqualFold(vol, "none") || strings.EqualFold(vol, "cdrom") {
		return ""
	}
	if idx := strings.IndexByte(vol, ':'); idx > 0 {
		prefix := vol[:idx]
		rest := vol[idx+1:]
		if !strings.Contains(prefix, "/") && rest != "" {
			vol = rest
		}
	}
	return vol
}

func parsePVEDisk(raw string) (vol string, size string) {
	parts := strings.Split(strings.TrimSpace(raw), ",")
	for i, part := range parts {
		tok := strings.TrimSpace(part)
		if tok == "" {
			continue
		}
		if i == 0 && !strings.Contains(tok, "=") {
			vol = tok
			continue
		}
		k, v, ok := strings.Cut(tok, "=")
		if !ok {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "size":
			size = strings.TrimSpace(v)
		case "file", "volume":
			if vol == "" {
				vol = strings.TrimSpace(v)
			}
		}
	}
	return vol, size
}

func resolveDiskPathFromConf(paths Paths, vmid int, diskVol string) string {
	defaultPath := filepath.Join(VMStorageDir(paths, vmid), "disk.qcow2")
	vol := strings.TrimSpace(diskVol)
	if vol == "" {
		return defaultPath
	}
	if idx := strings.IndexByte(vol, ':'); idx > 0 && !strings.Contains(vol[:idx], "/") {
		rel := strings.TrimPrefix(vol[idx+1:], "/")
		inVMs := filepath.Join(paths.VMsDir, filepath.FromSlash(rel))
		if isRegularFile(inVMs) {
			return inVMs
		}
		inLab := filepath.Join(paths.LabDir, filepath.FromSlash(rel))
		if isRegularFile(inLab) {
			return inLab
		}
		return inVMs
	}
	if filepath.IsAbs(vol) {
		return filepath.Clean(vol)
	}
	return filepath.Join(paths.LabDir, filepath.FromSlash(vol))
}

func formatPVEVGA(rawVGA, displayDev string) string {
	switch strings.TrimSpace(displayDev) {
	case "none":
		return "none"
	case "virtio-gpu-pci", "virtio":
		return "virtio"
	case "", DefaultDisplayDevice, "std", "bochs":
		v := strings.TrimSpace(rawVGA)
		if v == "std" || v == "bochs" || v == DefaultDisplayDevice {
			return v
		}
		return "std"
	default:
		return strings.TrimSpace(displayDev)
	}
}

func mapPVEVGAToDisplayDevice(vga string) string {
	first := strings.TrimSpace(vga)
	if idx := strings.IndexByte(first, ','); idx >= 0 {
		first = strings.TrimSpace(first[:idx])
	}
	switch strings.ToLower(first) {
	case "", "std", "bochs", "bochs-display", "qxl":
		return DefaultDisplayDevice
	case "virtio", "virtio-gl", "virtio-gpu-pci":
		return "virtio-gpu-pci"
	case "none", "serial0":
		return "none"
	default:
		return first
	}
}
