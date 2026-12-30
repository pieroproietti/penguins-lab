package api2

// VersionInfo matches `GET /api2/json/version`.
type VersionInfo struct {
	Version string `json:"version"`
	Release string `json:"release"`
	RepoID  string `json:"repoid"`
}

// TicketRequest represents parameters for `POST /api2/json/access/ticket`.
type TicketRequest struct {
	Username string `json:"username"`
	Realm    string `json:"realm"`
	Password string `json:"password"`
}

// TicketResponse matches Proxmox VE's `POST /api2/json/access/ticket` `data` object.
type TicketResponse struct {
	Username            string `json:"username"`
	Ticket              string `json:"ticket"`
	CSRFPreventionToken string `json:"CSRFPreventionToken"`
}

// CreateUserRequest represents parameters for `POST /api2/json/access/users`.
type CreateUserRequest struct {
	UserID   string `json:"userid"`
	Password string `json:"password"`
	Comment  string `json:"comment,omitempty"`
	Enable   *bool  `json:"enable,omitempty"`
}

// CreateTokenRequest represents parameters for `POST /api2/json/access/users/{userid}/token/{tokenid}`.
type CreateTokenRequest struct {
	Comment string `json:"comment,omitempty"`
	Expire  int64  `json:"expire,omitempty"`
}

// NodeSummary matches each entry in `GET /api2/json/nodes`.
type NodeSummary struct {
	Node    string  `json:"node"`
	Status  string  `json:"status"`
	Local   bool    `json:"local"`
	Address string  `json:"address,omitempty"`
	CPU     float64 `json:"cpu"`
	MaxCPU  int     `json:"maxcpu"`
	Mem     int64   `json:"mem"`
	MaxMem  int64   `json:"maxmem"`
	Uptime  int64   `json:"uptime"`
}

// HostArchInfo describes a single QEMU/UEFI architecture in `GET /api2/json/nodes/{node}/status`.
type HostArchInfo struct {
	Name          string `json:"name"`
	Description   string `json:"description"`
	QemuBin       string `json:"qemu_bin"`
	Machine       string `json:"machine"`
	CPU           string `json:"cpu"`
	Accel         string `json:"accel"`
	NativeHost    bool   `json:"native_host"`
	RuntimeReady  bool   `json:"runtime_ready"`
	RuntimeSource string `json:"runtime_source,omitempty"`
	VMIDMin       int    `json:"vmid_min"`
	VMIDMax       int    `json:"vmid_max"`
	NextFreeVMID  int    `json:"next_free_vmid,omitempty"`
}

// NodeStatus matches `GET /api2/json/nodes/{node}/status` (combining Proxmox VE telemetry and Penguins Lab multi-arch metadata).
type NodeStatus struct {
	Node           string         `json:"node"`
	Hostname       string         `json:"hostname"`
	Status         string         `json:"status"`
	HostArch       string         `json:"host_arch"`
	GOARCH         string         `json:"goarch"`
	CPUs           int            `json:"cpus"`
	CPU            float64        `json:"cpu"`
	Mem            int64          `json:"mem"`
	MaxMem         int64          `json:"maxmem"`
	Uptime         int64          `json:"uptime"`
	KVMDevice      string         `json:"kvm_device"`
	KVMAvailable   bool           `json:"kvm_available"`
	LabDir         string         `json:"lab_dir"`
	DefaultSSHUser string         `json:"default_ssh_user"`
	PVEVersion     string         `json:"pveversion"`
	Archs          []HostArchInfo `json:"archs"`
}

// CreateVMRequest represents parameters for `POST /api2/json/nodes/{node}/qemu`.
type CreateVMRequest struct {
	VMID             int    `json:"vmid,omitempty"`
	Arch             string `json:"arch"`
	Name             string `json:"name,omitempty"`
	Profile          string `json:"profile,omitempty"`
	DiskSize         string `json:"disk_size,omitempty"`
	RAM              string `json:"ram,omitempty"`
	Memory           int    `json:"memory,omitempty"`
	SMP              int    `json:"smp,omitempty"`
	Cores            int    `json:"cores,omitempty"`
	ISO              string `json:"iso,omitempty"`
	IDE2             string `json:"ide2,omitempty"`
	StartAfterCreate bool   `json:"start_after_create,omitempty"`
	Start            bool   `json:"start,omitempty"`
}

// StartVMRequest represents parameters for `POST /api2/json/nodes/{node}/qemu/{vmid}/status/start`.
type StartVMRequest struct {
	ISO        *string `json:"iso,omitempty"`
	RAM        string  `json:"ram,omitempty"`
	SMP        int     `json:"smp,omitempty"`
	Foreground bool    `json:"foreground,omitempty"`
}

// StopVMRequest represents parameters for `POST .../status/stop` and `POST .../status/shutdown`.
type StopVMRequest struct {
	Force          *bool `json:"force,omitempty"`
	ForceStop      *bool `json:"forceStop,omitempty"`
	TimeoutSeconds int   `json:"timeout,omitempty"`
}

// UpdateVMConfigRequest represents parameters for `PUT|POST /api2/json/nodes/{node}/qemu/{vmid}/config`.
type UpdateVMConfigRequest struct {
	Name     *string `json:"name,omitempty"`
	Profile  *string `json:"profile,omitempty"`
	Delete   string  `json:"delete,omitempty"`
	SMP      *int    `json:"smp,omitempty"`
	Cores    *int    `json:"cores,omitempty"`
	RAM      *string `json:"ram,omitempty"`
	Memory   *int    `json:"memory,omitempty"`
	DiskSize *string `json:"disk_size,omitempty"`
	Size     *string `json:"size,omitempty"`
	ISO      *string `json:"iso,omitempty"`
	IDE2     *string `json:"ide2,omitempty"`
	SSHPort  *int    `json:"ssh_port,omitempty"`
	Boot     *string `json:"boot,omitempty"`
}

// VMConfigResponse matches `GET /api2/json/nodes/{node}/qemu/{vmid}/config`.
type VMConfigResponse struct {
	VMID    int    `json:"vmid"`
	Arch    string `json:"arch"`
	Name    string `json:"name"`
	Bios    string `json:"bios"`
	Boot    string `json:"boot"`
	Cores   int    `json:"cores"`
	Sockets int    `json:"sockets"`
	CPU     string `json:"cpu"`
	Memory  int    `json:"memory"`
	RAM     string `json:"ram"`
	IDE2    string `json:"ide2"`
	SCSI0   string `json:"scsi0"`
	SCSIHW  string `json:"scsihw"`
	Net0    string `json:"net0"`
	OSType  string `json:"ostype"`
	VGA     string `json:"vga"`
	SSHPort int    `json:"ssh_port"`
	Raw     string `json:"raw"`
}

// SpiceProxyResponse matches `POST /api2/json/nodes/{node}/qemu/{vmid}/spiceproxy`.
type SpiceProxyResponse struct {
	Type           string `json:"type"`
	Host           string `json:"host"`
	Port           int    `json:"port"`
	Title          string `json:"title"`
	DeleteThisFile int    `json:"delete-this-file"`
	VV             string `json:"vv"`
}

// SerialLogResponse matches `GET /api2/json/nodes/{node}/qemu/{vmid}/serial-log`.
type SerialLogResponse struct {
	VMID    int    `json:"vmid"`
	Arch    string `json:"arch"`
	Profile string `json:"profile"`
	LogFile string `json:"log_file"`
	Exists  bool   `json:"exists"`
	Content string `json:"content"`
}

// StorageSummary matches `GET /api2/json/nodes/{node}/storage`.
type StorageSummary struct {
	Storage string `json:"storage"`
	Type    string `json:"type"`
	Content string `json:"content"`
	Path    string `json:"path"`
	Active  int    `json:"active"`
	Enabled int    `json:"enabled"`
}

// StorageContentItem matches `GET /api2/json/nodes/{node}/storage/{storage}/content`.
type StorageContentItem struct {
	VolID     string `json:"volid"`
	Content   string `json:"content"`
	Format    string `json:"format"`
	Size      int64  `json:"size"`
	SizeBytes int64  `json:"size_bytes"`
	SizeHuman string `json:"size_human"`
	CTime     int64  `json:"ctime,omitempty"`
	ModTime   string `json:"mod_time,omitempty"`
	Name      string `json:"name"`
	RelPath   string `json:"rel_path"`
	ArchHint  string `json:"arch_hint,omitempty"`
}

// PeerNode describes an entry in `<LabDir>/nodes.json` for multi-node proxy routing.
type PeerNode struct {
	Node        string `json:"node"`
	Address     string `json:"address"`               // e.g. "192.168.1.20:7006"
	Fingerprint string `json:"fingerprint,omitempty"` // optional SHA-256 leaf cert fingerprint (`AA:BB:...`)
	Insecure    bool   `json:"insecure,omitempty"`
}
