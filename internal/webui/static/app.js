(function () {
  "use strict";

  const STORAGE_LANG_KEY = "penguins_lab_lang";
  const STORAGE_TASKS_COLLAPSED_KEY = "penguins_lab_tasks_collapsed";
  const STORAGE_TASKS_HEIGHT_KEY = "penguins_lab_tasks_height";
  const STORAGE_AUTH_KEY = "penguins_lab_auth";
  const AUTH_COOKIE_NAME = "LABAuthCookie";
  const TICKET_RENEW_AGE_SEC = 15 * 60;
  const TICKET_RENEW_RETRY_MS = 60 * 1000;
  const SUPPORTED_LOCALES = ["de", "en", "es", "fr", "it", "pl", "pt", "bg", "ru", "uk", "ja", "zh", "fa"];

  const AUTH_LABELS = {
    en: { title: "Penguins Lab — Login", user: "User name", pass: "Password", realm: "Realm", login: "Login", logout: "Logout", failed: "Login failed. Please try again." },
    it: { title: "Penguins Lab — Accesso", user: "Nome utente", pass: "Password", realm: "Realm", login: "Accedi", logout: "Esci", failed: "Autenticazione fallita. Riprova." },
    de: { title: "Penguins Lab — Anmeldung", user: "Benutzername", pass: "Passwort", realm: "Realm", login: "Anmelden", logout: "Abmelden", failed: "Anmeldung fehlgeschlagen." },
    es: { title: "Penguins Lab — Iniciar sesión", user: "Usuario", pass: "Contraseña", realm: "Reino", login: "Entrar", logout: "Salir", failed: "Error de autenticación." },
    fr: { title: "Penguins Lab — Connexion", user: "Utilisateur", pass: "Mot de passe", realm: "Royaume", login: "Connexion", logout: "Déconnexion", failed: "Échec de l'authentification." },
    pl: { title: "Penguins Lab — Logowanie", user: "Użytkownik", pass: "Hasło", realm: "Domena", login: "Zaloguj", logout: "Wyloguj", failed: "Logowanie nie powiodło się." },
    pt: { title: "Penguins Lab — Login", user: "Usuário", pass: "Senha", realm: "Realm", login: "Entrar", logout: "Sair", failed: "Falha na autenticação." },
    bg: { title: "Penguins Lab — Вход", user: "Потребител", pass: "Парола", realm: "Област", login: "Вход", logout: "Изход", failed: "Неуспешно удостоверяване." },
    ru: { title: "Penguins Lab — Вход", user: "Пользователь", pass: "Парола", realm: "Область", login: "Войти", logout: "Выйти", failed: "Ошибка аутентификации." },
    uk: { title: "Penguins Lab — Вхід", user: "Користувач", pass: "Пароль", realm: "Область", login: "Увійти", logout: "Вийти", failed: "Помилка автентифікації." },
    ja: { title: "Penguins Lab — ログイン", user: "ユーザー名", pass: "パスワード", realm: "レルム", login: "ログイン", logout: "ログアウト", failed: "認証に失敗しました。" },
    zh: { title: "Penguins Lab — 登录", user: "用户名", pass: "密码", realm: "领域", login: "登录", logout: "退出", failed: "登录失败，请重试。" },
    fa: { title: "Penguins Lab — ورود", user: "نام کاربری", pass: "گذرواژه", realm: "قلمرو", login: "ورود", logout: "خروج", failed: "احراز هویت ناموفق بود." }
  };

  const FALLBACK_EN = {
    "web.page_title": "Penguins Lab — Virtual Environment",
    "web.brand.subtitle": "Multi-Arch Virtual Environment",
    "web.topbar.connecting": "Connecting...",
    "web.topbar.language": "Language",
    "web.topbar.refresh": "Refresh",
    "web.topbar.refresh_title": "Refresh status",
    "web.topbar.api_conn_failed": "API Connection Failed",
    "web.topbar.kvm_active": "KVM Active ({arch})",
    "web.topbar.tcg_fallback": "TCG Fallback",
    "web.topbar.api_sync_error": "API Sync Error",
    "web.topbar.node": "Node: {hostname}",
    "web.topbar.vms_count": "VMs: {active}/{total}",
    "web.sidebar.datacenter": "Datacenter",
    "web.sidebar.server_view": "Server View",
    "web.tree.host_node": "Host Node",
    "web.tree.node_badge": "node",
    "web.tree.vms_group": "Virtual Machines (01–99)",
    "web.tree.no_vms": "No VMs configured",
    "web.toolbar.start": "Start",
    "web.toolbar.stop": "Stop",
    "web.toolbar.shutdown": "Shutdown",
    "web.toolbar.force_stop": "Force Stop",
    "web.toolbar.reboot": "Reboot",
    "web.toolbar.console": "Console",
    "web.toolbar.connect": "Connect",
    "web.toolbar.ssh": "SSH",
    "web.toolbar.delete": "Delete",
    "web.toolbar.destroy": "Destroy",
    "web.toolbar.create_vm": "Create VM",
    "web.toolbar.connect_running_title": "Download .vv file to open SPICE console (virt-viewer)",
    "web.toolbar.connect_stopped_title": "Start the VM to open the SPICE console",
    "web.toolbar.host_label": "Host Node '{hostname}' ({arch})",
    "web.tabs.summary": "Summary",
    "web.tabs.hardware": "Hardware",
    "web.tabs.logs": "Logs",
    "web.tabs.console": "Console/Log",
    "web.status.running_pid": "RUNNING (PID {pid})",
    "web.status.running": "RUNNING",
    "web.status.stopped": "STOPPED",
    "web.runtime.isolated": "isolated",
    "web.runtime.system": "system",
    "web.runtime.missing": "missing",
    "web.host.backend_unreachable": "Unable to reach Penguins Lab backend",
    "web.host.retry_connection": "Retry Connection",
    "web.host.host_badge": "host",
    "web.host.card_arch": "Host Architecture",
    "web.host.card_kvm": "KVM Acceleration",
    "web.host.kvm_active_val": "Active",
    "web.host.kvm_rw": "{device} R/W",
    "web.host.kvm_not_accessible": "{device} not accessible",
    "web.host.card_vms": "Configured VMs",
    "web.host.card_vms_sub": "Running / Total (range 01–99)",
    "web.host.card_workspace": "Lab Workspace",
    "web.host.default_ssh_user": "Default SSH user: {user}",
    "web.host.arch_panel_title": "QEMU / EDK2 UEFI Architectures",
    "web.host.arch_panel_sub": "VMID 01–99 symmetry with Proxmox VE",
    "web.host.col_arch": "Arch",
    "web.host.col_vmid_range": "VMID Range",
    "web.host.col_qemu_bin": "QEMU Binary",
    "web.host.col_accel": "Acceleration",
    "web.host.col_runtime": "Runtime",
    "web.host.col_actions": "Actions",
    "web.vm.runtime_ready_isolated": "ready (isolated runtime)",
    "web.vm.runtime_ready_system": "ready (system)",
    "web.vm.runtime_missing_hint": "missing (run sudo lab setup)",
    "web.vm.download_vv": "Download vm-{vmid}.vv",
    "web.vm.spice_stopped_sub": "{host}:{port} (stopped)",
    "web.vm.open_spice_vv": "▣ Open SPICE (.vv)",
    "web.vm.spice_start_hint": "start the VM to download .vv",
    "web.vm.card_status": "Status",
    "web.vm.vm_stopped_sub": "VM stopped",
    "web.vm.allocated": "Allocated: {size}",
    "web.vm.disk_not_present": "not present",
    "web.vm.summary_title": "VM {vmid} Summary ({name})",
    "web.vm.guest_info_title": "Access & Configuration",
    "web.vm.field_vmid": "VMID",
    "web.vm.field_name": "Name",
    "web.vm.edit_name_title": "Rename VM",
    "web.vm.name_hint": "Leave empty to reset to default (vm-{vmid})",
    "web.vm.field_arch_profile": "Architecture / Profile",
    "web.vm.field_qemu_bin": "QEMU Binary",
    "web.vm.field_iso": "ISO Image",
    "web.vm.iso_none_uefi": "None (UEFI disk boot)",
    "web.vm.field_started_at": "Started At",
    "web.vm.field_spice_viewer": "SPICE Viewer",
    "web.vm.field_ssh_access": "SSH Access",
    "web.vm.field_serial_log": "Serial Log",
    "web.vm.uptime": "Uptime",
    "web.vm.node": "Node",
    "web.vm.cpu_usage": "CPU usage",
    "web.vm.mem_usage": "Memory usage",
    "web.vm.bootdisk_size": "Bootdisk size",
    "web.vm.cpu_of": "{pct}% of {cpus} CPU(s)",
    "web.vm.usage_of": "{pct}% ({used} of {max})",
    "web.vm.ssh_port": "SSH Port",
    "web.vm.ssh_command": "SSH Command",
    "web.vm.quick_boot_empty": "— Boot from qcow2 disk (no ISO) —",
    "web.vm.iso_external": "{iso} (external)",
    "web.hw.title": "Hardware Configuration — VM {vmid}",
    "web.hw.edit": "Edit",
    "web.hw.insert_iso": "Insert ISO",
    "web.hw.change_iso": "Change ISO",
    "web.hw.eject": "Eject",
    "web.hw.save": "Save",
    "web.hw.edit_title": "Edit {item} — VM {vmid}",
    "web.hw.stop_to_edit": "Stop the VM to edit hardware settings",
    "web.hw.live_cdrom_hint": "Name and CD/DVD (ISO) can be edited live; stop the VM to edit other hardware",
    "web.hw.edit_hint": "Select or double-click a hardware item to edit",
    "web.hw.disk_grow_hint": "Disk size (e.g. 16G, 32G, 64G — can only be increased)",
    "web.hw.boot_order": "Boot Order",
    "web.hw.boot_iso_first": "CD-ROM / ISO first (order=ide2;scsi0)",
    "web.hw.boot_disk_first": "Hard Disk first (order=scsi0;ide2)",
    "web.hw.updated": "VM {vmid}: hardware configuration updated",
    "web.hw.memory": "Memory",
    "web.hw.processors": "Processors",
    "web.hw.bios": "BIOS / Firmware",
    "web.hw.nvram_present": "present",
    "web.hw.nvram_auto": "auto-generated",
    "web.hw.machine": "Machine",
    "web.hw.display": "Display (vga)",
    "web.hw.hard_disk": "Hard Disk (scsi0)",
    "web.hw.cdrom": "CD/DVD Drive (ide2)",
    "web.hw.network": "Network (net0)",
    "web.console.empty_log": "[Log file is empty — waiting for guest serial output...]",
    "web.console.no_log": "[No serial log found for VM {vmid} ({file}). Start the VM to record serial console output.]",
    "web.console.title": "Serial Console / Log",
    "web.console.auto_refresh": "Auto-refresh",
    "web.console.reload_log": "↻ Reload Log",
    "web.console.download_vv_title": "Download {url} (virt-viewer)",
    "web.stop.title": "Stop VM {vmid} ({name})",
    "web.stop.prompt": "Choose how to stop VM {vmid}:",
    "web.stop.acpi": "■ ACPI Shutdown (QMP)",
    "web.stop.hard": "⚡ Hard Stop (--force)",
    "web.destroy.title": "Destroy VM {vmid} ({name})",
    "web.destroy.prompt": "Permanently delete the qcow2 disk, NVRAM, and configuration of VM {vmid} ({arch}/{profile})?",
    "web.destroy.running_warn": "This VM is currently running (PID {pid}). Confirming will forcefully stop and delete it.",
    "web.destroy.confirm": "✕ Destroy Permanently",
    "web.create.title": "+ Create New VM",
    "web.create.arch": "Architecture",
    "web.create.profile": "Profile (e.g. test, furnace, eggs)",
    "web.create.vmid": "VMID (01–99, empty = auto)",
    "web.create.auto": "Auto",
    "web.create.auto_next": "Auto ({vmid})",
    "web.create.disk": "qcow2 Disk",
    "web.create.smp": "vCPU (SMP)",
    "web.create.ram": "RAM",
    "web.create.iso": "ISO Image (optional)",
    "web.create.no_iso": "— No ISO —",
    "web.create.start_after": "Start VM immediately after creation",
    "web.create.submit": "Create VM",
    "web.tasks.title": "Tasks",
    "web.tasks.empty": "No recent tasks",
    "web.tasks.col_start": "Start Time",
    "web.tasks.col_end": "End Time",
    "web.tasks.col_node": "Node",
    "web.tasks.col_desc": "Description",
    "web.tasks.col_status": "Status",
    "web.tasks.detail_title": "Task Viewer — {desc}",
    "web.modal.action": "Action",
    "web.common.loading": "Loading...",
    "web.common.retry": "Retry",
    "web.common.copy": "Copy",
    "web.common.copied": "✓ Copied",
    "web.common.close": "Close",
    "web.common.cancel": "Cancel",
    "web.err.ui_error": "UI Error",
    "web.err.web_ui_error": "Web UI Error",
    "web.err.api_error": "API Error: {err}",
    "web.err.iso_warning": "ISO storage warning: {err}",
    "web.err.read_logs": "Failed to read logs: {err}",
    "web.err.save_iso": "Failed to save ISO on VM {vmid}: {err}",
    "web.err.eject_iso": "Failed to eject ISO on VM {vmid}: {err}",
    "web.err.update_hw": "Failed to update VM {vmid}: {err}",
    "web.err.action_failed": "Failed to {action} VM {vmid}: {err}",
    "web.err.spice_error": "SPICE console error: {err}",
    "web.err.vm_not_running_spice": "VM {vmid} is not running: start it before opening the SPICE console.",
    "web.err.destroy_failed": "Failed to destroy VM {vmid}: {err}",
    "web.err.create_failed": "Failed to create VM: {err}",
    "web.banner.iso_set": "VM {vmid}: ISO set to {iso}",
    "web.banner.iso_cleared": "VM {vmid}: ISO cleared (UEFI disk boot)",
    "web.banner.iso_ejected": "VM {vmid}: CD-ROM ISO ejected",
    "web.banner.renamed": "VM {vmid}: name set to {name}",
    "web.banner.action_done": "Action '{action}' executed on VM {vmid}",
    "web.banner.destroyed": "VM {vmid} destroyed.",
    "web.banner.created": "Created VM {vmid}",
    "web.ssh.title": "SSH Connection — VM {vmid} ({name})",
    "web.ssh.desc": "Connect via SSH using the forwarded host port:",
    "web.storage.panel_title": "Storage local-iso",
    "web.storage.files_count": "{count} .iso files",
    "web.storage.empty": "No .iso files found in ISO storage.",
    "web.storage.col_iso": "ISO Image",
    "web.storage.col_arch": "Arch",
    "web.storage.col_size": "Size",
    "web.storage.col_modified": "Modified",
    "web.storage.col_actions": "Actions",
    "web.storage.create_with_iso": "+ Create VM with ISO",
    "web.storage.multi_unknown": "multi/unknown",
    "web.ctx.node_title": "Node '{node}'",
    "web.ctx.vm_title": "VM {vmid} ({name})",
    "web.ctx.bulk_start": "Bulk Start",
    "web.ctx.bulk_shutdown": "Bulk Shutdown",
    "web.ctx.bulk_confirm_start": "Start all stopped VMs on node '{node}' ({count})?",
    "web.ctx.bulk_confirm_shutdown": "Gracefully shut down all running VMs on node '{node}' ({count})?",
    "web.ctx.host_shell": "Host CLI / SSH",
    "web.ctx.host_shell_desc": "Manage node '{node}' from terminal or via SSH:",
    "web.ctx.cdrom_iso": "CD/DVD (ISO)...",
    "web.stop.force_confirm_title": "Force Stop VM {vmid} ({name})",
    "web.stop.force_confirm_prompt": "Immediately terminate the QEMU process for VM {vmid} (--force)? Unsaved guest data may be lost.",
    "web.tabs.options": "Options",
    "web.tabs.task_history": "Task History",
    "web.tabs.iso_storage": "ISO Storage",
    "web.tasks.col_user": "User name",
    "web.tasks.col_upid": "UPID",
    "web.tasks.dblclick_hint": "Double-click a task (UPID) to open live log",
    "web.tasks.tab_output": "Output",
    "web.tasks.tab_status": "Status",
    "web.tasks.stop_task": "Stop Task",
    "web.tasks.duration": "Duration",
    "web.tasks.status_running": "RUNNING",
    "web.tasks.view_log": "View Task",
  };

  const bootInfo = (typeof window !== "undefined" && window.Proxmox && typeof window.Proxmox === "object")
    ? window.Proxmox
    : {};

  const state = {
    lang: "en",
    i18n: FALLBACK_EN,
    node: String(bootInfo.NodeName || "").trim(),
    auth: {
      username: String(bootInfo.UserName || "").trim(),
      csrfToken: String(bootInfo.CSRFPreventionToken || "").trim(),
      ticket: "",
      renewing: false,
      lastRenewAttemptMs: 0,
    },
    host: null,
    vms: [],
    isos: [],
    tasks: [],
    treeExpanded: true,
    selectedType: "host", // "host" | "vm"
    selectedVMID: null,
    userSelectedNode: false,
    activeTab: "summary", // VM: "summary"|"logs"|"hardware"|"options"|"tasks"; Host: "summary"|"storage"|"tasks"
    selectedHWKey: "name",
    logsCache: null,
    autoRefreshLogs: true,
    tasksCollapsed: false,
    selectedTaskUPID: "",
    taskViewerTimer: null,
    taskViewerTab: "output",
    busy: false,
    initialized: false,
    apiError: null,
    vmISOSelection: {},
  };

  const els = {
    brandSubtitle: document.getElementById("brand-subtitle"),
    sidebarTitle: document.getElementById("sidebar-server-view"),
    langSelect: document.getElementById("lang-select"),
    pills: document.getElementById("topbar-pills"),
    tree: document.getElementById("resource-tree"),
    selectedIcon: document.getElementById("selected-icon"),
    selectedLabel: document.getElementById("selected-label"),
    vmToolbarActions: document.getElementById("vm-toolbar-actions"),
    tabsNav: document.getElementById("view-tabs"),
    banner: document.getElementById("status-banner"),
    content: document.getElementById("content-pane"),
    btnRefresh: document.getElementById("btn-refresh"),
    actCreate: document.getElementById("act-create"),
    actStart: document.getElementById("act-start"),
    actStop: document.getElementById("act-stop"),
    actStopCaret: document.getElementById("act-stop-caret"),
    stopMenu: document.getElementById("stop-menu"),
    menuShutdown: document.getElementById("menu-shutdown"),
    menuReboot: document.getElementById("menu-reboot"),
    menuForceStop: document.getElementById("menu-force-stop"),
    actConsole: document.getElementById("act-console"),
    actDelete: document.getElementById("act-delete"),
    taskPanel: document.getElementById("task-panel"),
    taskResizer: document.getElementById("task-resizer"),
    taskDrawer: document.getElementById("task-drawer"),
    taskToggle: document.getElementById("task-toggle"),
    taskChevron: document.getElementById("task-chevron"),
    taskTitle: document.getElementById("task-panel-title"),
    taskCount: document.getElementById("task-count"),
    taskRunningBadge: document.getElementById("task-running-badge"),
    taskDblclickHint: document.getElementById("task-dblclick-hint"),
    taskLatest: document.getElementById("task-latest"),
    taskTbody: document.getElementById("task-tbody"),
    thTaskStart: document.getElementById("th-task-start"),
    thTaskEnd: document.getElementById("th-task-end"),
    thTaskNode: document.getElementById("th-task-node"),
    thTaskUser: document.getElementById("th-task-user"),
    thTaskDesc: document.getElementById("th-task-desc"),
    thTaskUpid: document.getElementById("th-task-upid"),
    thTaskStatus: document.getElementById("th-task-status"),
    ctxMenu: document.getElementById("pve-context-menu"),
    ctxHeader: document.getElementById("pve-ctx-header"),
    ctxList: document.getElementById("pve-ctx-list"),
    modalBackdrop: document.getElementById("modal-backdrop"),
    modalDialog: document.getElementById("modal-dialog"),
    modalTitle: document.getElementById("modal-title"),
    modalBody: document.getElementById("modal-body"),
    modalClose: document.getElementById("modal-close"),
    userBadge: document.getElementById("user-badge"),
    btnLogout: document.getElementById("btn-logout"),
    loginBackdrop: document.getElementById("login-backdrop"),
    loginTitle: document.getElementById("login-title"),
    lblLoginUser: document.getElementById("lbl-login-user"),
    lblLoginPass: document.getElementById("lbl-login-pass"),
    lblLoginRealm: document.getElementById("lbl-login-realm"),
    lblLoginLang: document.getElementById("lbl-login-lang"),
    formLogin: document.getElementById("form-login"),
    loginUsername: document.getElementById("login-username"),
    loginPassword: document.getElementById("login-password"),
    loginRealm: document.getElementById("login-realm"),
    loginLang: document.getElementById("login-lang"),
    loginError: document.getElementById("login-error"),
    btnLoginSubmit: document.getElementById("btn-login-submit"),
  };

  function matchSupportedLocale(raw) {
    if (!raw) return "";
    const clean = String(raw).trim().toLowerCase().split(/[.@,;]/)[0];
    if (!clean) return "";
    if (SUPPORTED_LOCALES.indexOf(clean) !== -1) return clean;
    const primary = clean.split(/[-_]/)[0];
    if (SUPPORTED_LOCALES.indexOf(primary) !== -1) return primary;
    return "";
  }

  function detectInitialLocale() {
    try {
      const saved = window.localStorage && window.localStorage.getItem(STORAGE_LANG_KEY);
      const fromStorage = matchSupportedLocale(saved);
      if (fromStorage) return fromStorage;
    } catch (_) {
      // Ignore storage access restrictions
    }
    const fromNav = matchSupportedLocale(navigator.language);
    if (fromNav) return fromNav;
    if (Array.isArray(navigator.languages)) {
      for (const cand of navigator.languages) {
        const matched = matchSupportedLocale(cand);
        if (matched) return matched;
      }
    }
    return "en";
  }

  function persistLocaleChoice(code) {
    try {
      if (window.localStorage) {
        window.localStorage.setItem(STORAGE_LANG_KEY, code);
      }
    } catch (_) {
      // Ignore storage write failures
    }
  }

  function loadTasksCollapsedPref() {
    try {
      if (window.localStorage) {
        state.tasksCollapsed = window.localStorage.getItem(STORAGE_TASKS_COLLAPSED_KEY) === "1";
      }
    } catch (_) {
      // Ignore storage read failures
    }
  }

  function setTasksCollapsed(collapsed) {
    state.tasksCollapsed = Boolean(collapsed);
    if (els.taskPanel) {
      els.taskPanel.classList.toggle("collapsed", state.tasksCollapsed);
    }
    if (els.taskChevron) {
      els.taskChevron.textContent = state.tasksCollapsed ? "▸" : "▾";
    }
    if (els.taskToggle) {
      els.taskToggle.setAttribute("aria-expanded", state.tasksCollapsed ? "false" : "true");
    }
    try {
      if (window.localStorage) {
        window.localStorage.setItem(STORAGE_TASKS_COLLAPSED_KEY, state.tasksCollapsed ? "1" : "0");
      }
    } catch (_) {
      // Ignore storage write failures
    }
  }

  function applyDocumentDirection(code) {
    document.documentElement.lang = code;
    document.documentElement.dir = code === "fa" ? "rtl" : "ltr";
  }

  function t(key, vars) {
    let tmpl = (state.i18n && state.i18n[key]) || FALLBACK_EN[key] || key;
    if (vars && tmpl.indexOf("{") !== -1) {
      tmpl = tmpl.replace(/\{([a-zA-Z0-9_]+)\}/g, (full, k) =>
        Object.prototype.hasOwnProperty.call(vars, k) ? String(vars[k]) : full
      );
    }
    return tmpl;
  }

  function updatePageTitle() {
    const hostName = state.host && state.host.hostname ? String(state.host.hostname).trim() : "";
    if (hostName) {
      document.title = hostName + ": lab";
    } else if (!document.title || document.title.indexOf(": lab") === -1) {
      document.title = "lab";
    }
  }

  function applyStaticTranslations() {
    updatePageTitle();
    if (els.brandSubtitle) els.brandSubtitle.textContent = t("web.brand.subtitle");
    if (els.sidebarTitle) els.sidebarTitle.textContent = t("web.sidebar.server_view");
    if (els.langSelect) {
      const langLabel = t("web.topbar.language");
      els.langSelect.title = langLabel;
      els.langSelect.setAttribute("aria-label", langLabel);
      if (els.langSelect.value !== state.lang) {
        els.langSelect.value = state.lang;
      }
    }
    if (els.btnRefresh) {
      els.btnRefresh.title = t("web.topbar.refresh_title");
      els.btnRefresh.setAttribute("aria-label", t("web.topbar.refresh"));
    }
    if (els.actCreate) els.actCreate.textContent = t("web.toolbar.create_vm");
    if (els.actStart) els.actStart.textContent = "▶ " + t("web.toolbar.start");
    if (els.actStop) els.actStop.textContent = "■ " + t("web.toolbar.stop");
    if (els.menuShutdown) els.menuShutdown.textContent = "■ " + t("web.toolbar.shutdown");
    if (els.menuReboot) els.menuReboot.textContent = "↻ " + t("web.toolbar.reboot");
    if (els.menuForceStop) els.menuForceStop.textContent = "⚡ " + t("web.toolbar.force_stop");
    if (els.actConsole) els.actConsole.textContent = ">_ " + t("web.toolbar.console");
    if (els.actDelete) els.actDelete.textContent = "✕ " + t("web.toolbar.delete");

    if (els.tabsNav) {
      for (const btn of els.tabsNav.querySelectorAll(".tab-btn")) {
        const tab = btn.dataset.tab;
        if (tab === "summary") btn.textContent = t("web.tabs.summary");
        else if (tab === "logs") btn.textContent = t("web.tabs.console");
        else if (tab === "hardware") btn.textContent = t("web.tabs.hardware");
        else if (tab === "options") btn.textContent = t("web.tabs.options");
        else if (tab === "storage") btn.textContent = t("web.tabs.iso_storage");
        else if (tab === "tasks") btn.textContent = t("web.tabs.task_history");
      }
    }

    if (els.taskTitle) els.taskTitle.textContent = t("web.tasks.title");
    if (els.taskDblclickHint) els.taskDblclickHint.textContent = t("web.tasks.dblclick_hint");
    if (els.thTaskStart) els.thTaskStart.textContent = t("web.tasks.col_start");
    if (els.thTaskEnd) els.thTaskEnd.textContent = t("web.tasks.col_end");
    if (els.thTaskNode) els.thTaskNode.textContent = t("web.tasks.col_node");
    if (els.thTaskUser) els.thTaskUser.textContent = t("web.tasks.col_user");
    if (els.thTaskDesc) els.thTaskDesc.textContent = t("web.tasks.col_desc");
    if (els.thTaskUpid) els.thTaskUpid.textContent = t("web.tasks.col_upid");
    if (els.thTaskStatus) els.thTaskStatus.textContent = t("web.tasks.col_status");

    const al = AUTH_LABELS[state.lang] || AUTH_LABELS.en;
    if (els.loginTitle) els.loginTitle.textContent = al.title;
    if (els.lblLoginUser) els.lblLoginUser.textContent = al.user;
    if (els.lblLoginPass) els.lblLoginPass.textContent = al.pass;
    if (els.lblLoginRealm) els.lblLoginRealm.textContent = al.realm;
    if (els.lblLoginLang) els.lblLoginLang.textContent = t("web.topbar.language");
    if (els.btnLoginSubmit) els.btnLoginSubmit.textContent = al.login;
    if (els.btnLogout) {
      els.btnLogout.textContent = al.logout;
      els.btnLogout.title = al.logout;
    }
    if (els.loginLang && els.loginLang.value !== state.lang) {
      els.loginLang.value = state.lang;
    }

    if (!state.host && !state.apiError && els.pills) {
      setHTMLIfChanged(els.pills, '<span class="pill pill-muted">' + esc(t("web.topbar.connecting")) + "</span>");
    }
  }

  async function loadLocale(rawCode, rerender) {
    const code = matchSupportedLocale(rawCode) || "en";
    state.lang = code;
    applyDocumentDirection(code);
    if (els.langSelect && els.langSelect.value !== code) {
      els.langSelect.value = code;
    }
    if (els.loginLang && els.loginLang.value !== code) {
      els.loginLang.value = code;
    }

    try {
      const catalog = await apiJSON("/api2/json/i18n/" + encodeURIComponent(code));
      if (catalog && typeof catalog === "object") {
        state.i18n = Object.assign({}, FALLBACK_EN, catalog);
      } else {
        state.i18n = FALLBACK_EN;
      }
    } catch (_) {
      state.i18n = FALLBACK_EN;
    }

    applyStaticTranslations();

    if (rerender) {
      els.content.dataset.viewKey = "";
      els.content._lastHTML = null;
      renderTopbar();
      renderTree();
      renderToolbarAndTabs();
      renderContent();
      renderTasks();
    }
  }

  function esc(val) {
    if (val === null || val === undefined) return "";
    return String(val)
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;")
      .replace(/'/g, "&#39;");
  }

  function formatBytes(b) {
    if (!b || b <= 0) return "0 B";
    const units = ["B", "KiB", "MiB", "GiB", "TiB"];
    let idx = 0;
    let v = b;
    while (v >= 1024 && idx < units.length - 1) {
      v /= 1024;
      idx++;
    }
    return (idx === 0 ? v : v.toFixed(1)) + " " + units[idx];
  }

  function formatUptime(sec) {
    const s = Number(sec || 0);
    if (!s || s <= 0) return "-";
    const days = Math.floor(s / 86400);
    const hrs = Math.floor((s % 86400) / 3600);
    const mins = Math.floor((s % 3600) / 60);
    const secs = Math.floor(s % 60);
    const hhmmss =
      String(hrs).padStart(2, "0") + ":" +
      String(mins).padStart(2, "0") + ":" +
      String(secs).padStart(2, "0");
    return days > 0 ? (days + "d " + hhmmss) : hhmmss;
  }

  function formatTimestamp(unixSec) {
    if (!unixSec) return "-";
    const d = new Date(Number(unixSec) * 1000);
    if (Number.isNaN(d.getTime())) return "-";
    const pad = (n) => String(n).padStart(2, "0");
    return (
      d.getFullYear() + "-" + pad(d.getMonth() + 1) + "-" + pad(d.getDate()) + " " +
      pad(d.getHours()) + ":" + pad(d.getMinutes()) + ":" + pad(d.getSeconds())
    );
  }

  function buildGaugeHTML(ratio, labelText) {
    const clamped = Math.max(0, Math.min(1, Number(ratio || 0)));
    const pctNum = (clamped * 100).toFixed(1);
    let fillCls = "gauge-fill";
    if (clamped >= 0.9) fillCls += " crit";
    else if (clamped >= 0.75) fillCls += " warn";
    return (
      '<div class="gauge-block">' +
        '<div class="gauge-meta"><span>' + esc(labelText) + "</span></div>" +
        '<div class="gauge-track"><div class="' + fillCls + '" style="width:' + pctNum + '%"></div></div>' +
      "</div>"
    );
  }

  function showBanner(msg, isErr) {
    clearTimeout(showBanner._timer);
    if (!msg) {
      els.banner.classList.add("hidden");
      return;
    }
    els.banner.textContent = msg;
    els.banner.className = "status-banner " + (isErr ? "err" : "ok");
    if (!isErr) {
      showBanner._timer = setTimeout(() => els.banner.classList.add("hidden"), 6500);
    }
  }

  function isAuthenticated() {
    return Boolean(state.auth && state.auth.username && state.auth.csrfToken);
  }

  function syncAuthChrome() {
    if (els.userBadge) {
      if (isAuthenticated()) {
        els.userBadge.textContent = state.auth.username;
        els.userBadge.classList.remove("hidden");
      } else {
        els.userBadge.textContent = "";
        els.userBadge.classList.add("hidden");
      }
    }
    if (els.btnLogout) {
      els.btnLogout.classList.toggle("hidden", !isAuthenticated());
    }
  }

  function readAuthCookieTicket() {
    const raw = (typeof document !== "undefined" && document.cookie) ? String(document.cookie) : "";
    if (!raw) return "";
    const prefix = AUTH_COOKIE_NAME + "=";
    for (const part of raw.split(";")) {
      const seg = part.trim();
      if (seg.startsWith(prefix)) {
        const val = seg.slice(prefix.length).trim();
        if (!val) continue;
        try {
          return decodeURIComponent(val);
        } catch (_) {
          return val;
        }
      }
    }
    return "";
  }

  function parseTicketTimestampSec(ticket) {
    const t = String(ticket || "").trim();
    const sep = t.indexOf("::");
    if (sep <= 0) return 0;
    const parts = t.slice(0, sep).split(":");
    if (parts.length !== 3 || !/^[0-9A-Fa-f]{8}$/.test(parts[2])) return 0;
    const sec = parseInt(parts[2], 16);
    return Number.isFinite(sec) && sec > 0 ? sec : 0;
  }

  function loadStoredSession() {
    const cookieTicket = readAuthCookieTicket();
    if (cookieTicket) {
      state.auth.ticket = cookieTicket;
    }
    if (isAuthenticated()) {
      syncAuthChrome();
      return;
    }
    try {
      const raw = window.sessionStorage && window.sessionStorage.getItem(STORAGE_AUTH_KEY);
      if (raw) {
        const parsed = JSON.parse(raw);
        if (parsed && parsed.username && parsed.csrfToken) {
          state.auth.username = String(parsed.username);
          state.auth.csrfToken = String(parsed.csrfToken);
          if (!state.auth.ticket && parsed.ticket) {
            state.auth.ticket = String(parsed.ticket);
          }
        }
      }
    } catch (_) {
      // Ignore storage access errors
    }
    syncAuthChrome();
  }

  function saveAuthSession(username, ticket, csrfToken) {
    state.auth.username = String(username || "");
    state.auth.csrfToken = String(csrfToken || "");
    if (ticket) {
      state.auth.ticket = String(ticket);
      const secureAttr = window.location && window.location.protocol === "https:" ? "; Secure" : "";
      document.cookie = AUTH_COOKIE_NAME + "=" + encodeURIComponent(ticket) + "; Path=/; SameSite=Lax" + secureAttr;
    }
    try {
      if (window.sessionStorage) {
        window.sessionStorage.setItem(STORAGE_AUTH_KEY, JSON.stringify({
          username: state.auth.username,
          csrfToken: state.auth.csrfToken,
          ticket: state.auth.ticket || "",
        }));
      }
    } catch (_) {
      // Ignore storage write errors
    }
    syncAuthChrome();
  }

  function clearAuthSession() {
    state.auth.username = "";
    state.auth.csrfToken = "";
    state.auth.ticket = "";
    state.auth.lastRenewAttemptMs = 0;
    const secureAttr = window.location && window.location.protocol === "https:" ? "; Secure" : "";
    document.cookie = AUTH_COOKIE_NAME + "=; Path=/; Max-Age=0; SameSite=Lax" + secureAttr;
    try {
      if (window.sessionStorage) {
        window.sessionStorage.removeItem(STORAGE_AUTH_KEY);
      }
    } catch (_) {
      // Ignore storage errors
    }
    syncAuthChrome();
  }

  async function renewAuthTicketIfNeeded() {
    if (!isAuthenticated() || state.auth.renewing) return;
    const curTicket = state.auth.ticket || readAuthCookieTicket();
    if (!curTicket) return;
    state.auth.ticket = curTicket;

    const nowMs = Date.now();
    if (state.auth.lastRenewAttemptMs > 0 && (nowMs - state.auth.lastRenewAttemptMs) < TICKET_RENEW_RETRY_MS) {
      return;
    }
    const tsSec = parseTicketTimestampSec(curTicket);
    if (tsSec > 0) {
      const ageSec = Math.floor(nowMs / 1000) - tsSec;
      if (ageSec < TICKET_RENEW_AGE_SEC) {
        return;
      }
    }

    state.auth.renewing = true;
    state.auth.lastRenewAttemptMs = nowMs;
    try {
      const res = await apiJSON("/api2/json/access/ticket", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ username: state.auth.username, password: curTicket }),
      });
      if (res && res.ticket && res.CSRFPreventionToken) {
        saveAuthSession(res.username || state.auth.username, res.ticket, res.CSRFPreventionToken);
      }
    } catch (_) {
      // Keep active session on transient renewal failure; apiJSON will handle genuine 401 expiry
    } finally {
      state.auth.renewing = false;
    }
  }

  async function loadLoginDomains() {
    if (!els.loginRealm) return;
    try {
      const domains = await apiJSON("/api2/json/access/domains");
      if (Array.isArray(domains) && domains.length > 0) {
        let optsHTML = "";
        for (const d of domains) {
          const sel = d.default ? " selected" : "";
          const label = d.comment ? (d.comment + " (" + d.realm + ")") : d.realm;
          optsHTML += '<option value="' + esc(d.realm) + '"' + sel + ">" + esc(label) + "</option>";
        }
        els.loginRealm.innerHTML = optsHTML;
      }
    } catch (_) {
      // Keep built-in pam / lab options
    }
  }

  function openLoginModal(errMsg) {
    if (!els.loginBackdrop) return;
    if (els.loginError) {
      if (errMsg) {
        els.loginError.textContent = errMsg;
        els.loginError.classList.remove("hidden");
      } else {
        els.loginError.textContent = "";
        els.loginError.classList.add("hidden");
      }
    }
    els.loginBackdrop.classList.remove("hidden");
    loadLoginDomains();
    if (els.loginUsername && !els.loginUsername.value) {
      els.loginUsername.focus();
    } else if (els.loginPassword) {
      els.loginPassword.focus();
    }
  }

  function closeLoginModal() {
    if (els.loginBackdrop) {
      els.loginBackdrop.classList.add("hidden");
    }
    if (els.loginPassword) {
      els.loginPassword.value = "";
    }
    if (els.loginError) {
      els.loginError.textContent = "";
      els.loginError.classList.add("hidden");
    }
  }

  async function apiJSON(url, opts) {
    const reqOpts = Object.assign({ cache: "no-store", credentials: "same-origin" }, opts || {});
    const method = String(reqOpts.method || "GET").toUpperCase();
    const headers = Object.assign({}, reqOpts.headers || {});
    if (method !== "GET" && method !== "HEAD" && state.auth.csrfToken && url !== "/api2/json/access/ticket") {
      headers.CSRFPreventionToken = state.auth.csrfToken;
    }
    reqOpts.headers = headers;

    let res;
    try {
      res = await fetch(url, reqOpts);
    } catch (netErr) {
      const msg = netErr && netErr.message ? netErr.message : String(netErr);
      throw new Error("Connection failed to " + url + " (" + msg + ")");
    }
    const raw = await res.text();
    let payload = {};
    if (raw && raw.trim() !== "") {
      try {
        payload = JSON.parse(raw);
      } catch (parseErr) {
        if (res.ok) {
          throw new Error("Invalid JSON from " + url + ": " + parseErr.message);
        }
      }
    }

    if (res.status === 401 && url !== "/api2/json/access/ticket") {
      clearAuthSession();
      openLoginModal("");
      const authErr = new Error((payload && payload.message) || "Authentication required");
      authErr.unauthorized = true;
      throw authErr;
    }

    if (!res.ok) {
      let msg = (payload && (payload.message || payload.error)) || ("HTTP " + res.status + " on " + url);
      if (payload && payload.errors && typeof payload.errors === "object") {
        const details = Object.entries(payload.errors).map(([k, v]) => k + ": " + v).join("; ");
        if (details) msg += " (" + details + ")";
      }
      throw new Error(msg);
    }

    if (payload && Object.prototype.hasOwnProperty.call(payload, "data")) {
      return payload.data;
    }
    return payload;
  }

  function activeNodeName() {
    if (state.node) return state.node;
    if (state.host && state.host.node) return state.host.node;
    if (state.host && state.host.hostname) return state.host.hostname;
    return "localhost";
  }

  async function ensureNodeName() {
    if (state.node) return state.node;
    const nodes = await apiJSON("/api2/json/nodes");
    if (Array.isArray(nodes) && nodes.length > 0) {
      const localNode = nodes.find((n) => n.local) || nodes[0];
      if (localNode && localNode.node) {
        state.node = String(localNode.node);
        return state.node;
      }
    }
    state.node = "localhost";
    return state.node;
  }

  function formatTaskDescription(tk) {
    if (tk.description) return tk.description;
    const idLabel = tk.id ? ("VM " + String(tk.id).padStart(2, "0") + " - ") : "";
    const map = {
      qmcreate: "Create",
      qmstart: "Start",
      qmstop: "Stop",
      qmshutdown: "Shutdown",
      qmreboot: "Reboot",
      qmdestroy: "Destroy",
      qmconfig: "Configure",
    };
    return idLabel + (map[tk.type] || tk.type || "Task");
  }

  function normalizeTaskEntry(tk) {
    if (!tk || typeof tk !== "object") return tk;
    const rawSt = String(tk.status || "").trim();
    const upperSt = rawSt.toUpperCase();
    const isRunning = upperSt === "RUNNING" || (!tk.endtime && upperSt === "");
    const isOK = !isRunning && (upperSt === "OK" || upperSt === "");
    const isError = !isRunning && !isOK;
    return Object.assign({}, tk, {
      target_id: tk.id || "",
      id: tk.upid || tk.id,
      upid: tk.upid || "",
      isRunning: isRunning,
      ok: isOK,
      isError: isError,
      status: isRunning ? "RUNNING" : (rawSt || "OK"),
      description: formatTaskDescription(tk),
    });
  }

  async function waitForUPID(upid) {
    if (!upid || typeof upid !== "string" || !upid.startsWith("UPID:")) {
      return "";
    }
    const node = await ensureNodeName();
    const encUPID = encodeURIComponent(upid);
    const deadline = Date.now() + 60000;
    while (Date.now() < deadline) {
      const st = await apiJSON("/api2/json/nodes/" + encodeURIComponent(node) + "/tasks/" + encUPID + "/status");
      if (st && st.status === "stopped") {
        let logOut = "";
        try {
          const lines = await apiJSON("/api2/json/nodes/" + encodeURIComponent(node) + "/tasks/" + encUPID + "/log?start=0&limit=200");
          if (Array.isArray(lines)) {
            logOut = lines
              .map((l) => l.t || "")
              .filter((line) => line && line !== "TASK OK" && !line.startsWith("TASK ERROR:"))
              .join("\n")
              .trim();
          }
        } catch (_) {
          // Ignore log fetch error
        }
        if (st.exitstatus && st.exitstatus !== "OK") {
          throw new Error(st.exitstatus);
        }
        return logOut;
      }
      await new Promise((resolve) => setTimeout(resolve, 120));
    }
    throw new Error("Timed out waiting for task " + upid);
  }

  function setHTMLIfChanged(el, html) {
    if (!el) return false;
    if (el._lastHTML !== html) {
      el._lastHTML = html;
      el.innerHTML = html;
      return true;
    }
    return false;
  }

  function setContentView(viewKey, html) {
    if (els.content.dataset.viewKey !== viewKey) {
      els.content.dataset.viewKey = viewKey;
      els.content._lastHTML = html;
      els.content.innerHTML = html;
      return true;
    }
    return setHTMLIfChanged(els.content, html);
  }

  function pushLocalTask(task) {
    if (!task || typeof task !== "object") return;
    const idx = state.tasks.findIndex((x) => x.id && x.id === task.id);
    if (idx !== -1) {
      state.tasks[idx] = task;
    } else {
      state.tasks.unshift(task);
      if (state.tasks.length > 100) state.tasks.length = 100;
    }
    renderTasks();
  }

  function normalizeISOValue(raw, isos) {
    const trimmed = String(raw || "").trim();
    if (!trimmed) return "";
    const clean = trimmed.replace(/\\/g, "/").replace(/^\.\//, "");
    const list = Array.isArray(isos) ? isos : state.isos;
    for (const iso of list) {
      if (iso.rel_path === clean) return iso.rel_path;
    }
    const base = clean.split("/").pop();
    if (base) {
      for (const iso of list) {
        if (iso.name === base || iso.rel_path === "iso/" + base) {
          return iso.rel_path;
        }
      }
      if (clean === "iso/" + base) {
        return clean;
      }
    }
    return clean;
  }

  function computeISOsSignature(isos, extraISO) {
    const list = Array.isArray(isos) ? isos : [];
    const parts = [state.lang];
    for (const i of list) {
      parts.push((i.rel_path || "") + ":" + (i.size_bytes || 0) + ":" + (i.size_human || "") + ":" + (i.arch_hint || ""));
    }
    if (extraISO && !list.some((i) => i.rel_path === extraISO)) {
      parts.push("extra:" + extraISO);
    }
    return parts.join("|");
  }

  function buildISOOptionsHTML(isos, extraISO, emptyLabel) {
    let html = '<option value="">' + esc(emptyLabel) + "</option>";
    const list = Array.isArray(isos) ? isos : [];
    let foundExtra = !extraISO;
    for (const iso of list) {
      if (iso.rel_path === extraISO) foundExtra = true;
      const hint = iso.arch_hint ? " [" + iso.arch_hint + "]" : "";
      const sizePart = iso.size_human ? " (" + iso.size_human + ")" : "";
      html += '<option value="' + esc(iso.rel_path) + '">' + esc(iso.name + hint + sizePart) + "</option>";
    }
    if (!foundExtra && extraISO) {
      html += '<option value="' + esc(extraISO) + '">' + esc(t("web.vm.iso_external", { iso: extraISO })) + "</option>";
    }
    return html;
  }

  function getEffectiveVMISO(vm) {
    if (!vm) return "";
    const serverISO = normalizeISOValue(vm.iso, state.isos);
    const entry = state.vmISOSelection[vm.vmid];
    if (!entry) return serverISO;
    const entryVal = normalizeISOValue(entry.value, state.isos);
    if (entry.promise || entry.dirty) {
      if (!entry.promise && entryVal === serverISO) {
        entry.dirty = false;
      }
      return entryVal;
    }
    entry.value = serverISO;
    return serverISO;
  }

  function currentVM() {
    if (state.selectedType !== "vm") return null;
    return state.vms.find((v) => v.vmid === state.selectedVMID) || null;
  }

  function sortedVMs() {
    return state.vms.slice().sort((a, b) => {
      if (a.vmid !== b.vmid) return a.vmid - b.vmid;
      return String(a.name || "").localeCompare(String(b.name || ""));
    });
  }

  function renderFatalUIError(prefix, err) {
    const msg = prefix + ": " + (err && err.message ? err.message : String(err));
    showBanner(msg, true);
    if (!state.host) {
      setHTMLIfChanged(els.pills, '<span class="pill pill-red">' + esc(t("web.err.ui_error")) + "</span>");
    }
    const changed = setContentView("error:" + state.lang,
      '<div class="panel">' +
        '<div class="panel-header"><span style="color:var(--red-text);">' + esc(t("web.err.web_ui_error")) + "</span></div>" +
        '<div class="panel-body">' +
          '<p style="margin-top:0;">' + esc(msg) + "</p>" +
          '<button type="button" class="btn btn-primary" id="btn-retry-error">↻ ' + esc(t("web.common.retry")) + "</button>" +
        "</div>" +
      "</div>"
    );
    if (changed) {
      const retryBtn = document.getElementById("btn-retry-error");
      if (retryBtn) retryBtn.addEventListener("click", () => refreshAll(false));
    }
  }

  async function refreshAll(silent) {
    if (!isAuthenticated()) {
      openLoginModal("");
      return;
    }
    try {
      const node = await ensureNodeName();
      const encNode = encodeURIComponent(node);
      const [hostRes, vmsRes, isosRes, tasksRes] = await Promise.allSettled([
        apiJSON("/api2/json/nodes/" + encNode + "/status"),
        apiJSON("/api2/json/nodes/" + encNode + "/qemu"),
        apiJSON("/api2/json/nodes/" + encNode + "/storage/local-iso/content"),
        apiJSON("/api2/json/nodes/" + encNode + "/tasks?source=all&limit=50"),
      ]);

      for (const r of [hostRes, vmsRes, isosRes, tasksRes]) {
        if (r.status === "rejected" && r.reason && r.reason.unauthorized) {
          return;
        }
      }

      const errs = [];
      if (hostRes.status === "fulfilled" && hostRes.value && typeof hostRes.value === "object") {
        state.host = hostRes.value;
        if (state.host.node) state.node = state.host.node;
      } else if (hostRes.status === "rejected") {
        errs.push(hostRes.reason.message || String(hostRes.reason));
      }

      if (vmsRes.status === "fulfilled") {
        state.vms = Array.isArray(vmsRes.value) ? vmsRes.value : [];
      } else if (vmsRes.status === "rejected") {
        errs.push(vmsRes.reason.message || String(vmsRes.reason));
      }

      let isoErr = null;
      if (isosRes.status === "fulfilled") {
        state.isos = Array.isArray(isosRes.value) ? isosRes.value : [];
      } else if (isosRes.status === "rejected") {
        isoErr = isosRes.reason.message || String(isosRes.reason);
      }

      if (tasksRes.status === "fulfilled" && Array.isArray(tasksRes.value)) {
        state.tasks = tasksRes.value.map(normalizeTaskEntry);
      }

      if (errs.length > 0) {
        const hadPrevError = Boolean(state.apiError);
        state.apiError = errs.join(" | ");
        if (!silent || !state.initialized || !hadPrevError) {
          showBanner(t("web.err.api_error", { err: state.apiError }), true);
        }
      } else {
        const hadApiError = Boolean(state.apiError);
        state.apiError = null;
        if (isoErr) {
          if (!silent || !state.initialized) {
            showBanner(t("web.err.iso_warning", { err: isoErr }), true);
          }
        } else if (hadApiError) {
          showBanner("", false);
        }
        state.initialized = true;
      }

      const list = sortedVMs();
      if (!state.userSelectedNode && state.selectedType === "host" && list.length > 0) {
        state.selectedType = "vm";
        state.selectedVMID = list[0].vmid;
      } else if (state.selectedType === "vm" && !currentVM()) {
        state.selectedType = list.length > 0 ? "vm" : "host";
        state.selectedVMID = list.length > 0 ? list[0].vmid : null;
      }

      if (state.selectedType === "vm" && state.activeTab === "logs" && state.autoRefreshLogs) {
        await loadCurrentLogs();
      }

      try {
        renderTopbar();
        renderTree();
        renderToolbarAndTabs();
        renderContent();
        renderTasks();
      } catch (renderErr) {
        renderFatalUIError(t("web.err.web_ui_error"), renderErr);
      }
    } catch (err) {
      state.apiError = err && err.message ? err.message : String(err);
      renderFatalUIError(t("web.err.web_ui_error"), err);
    }
  }

  async function loadCurrentLogs() {
    const vm = currentVM();
    if (!vm) return;
    try {
      const node = encodeURIComponent(activeNodeName());
      state.logsCache = await apiJSON("/api2/json/nodes/" + node + "/qemu/" + vm.vmid_formatted + "/serial-log?lines=350");
    } catch (err) {
      state.logsCache = { exists: false, content: t("web.err.read_logs", { err: err.message }) };
    }
  }

  // 1. Top Bar: penguins-lab / current host on left, Create VM on right
  function renderTopbar() {
    updatePageTitle();
    if (!state.host) {
      if (state.apiError) {
        setHTMLIfChanged(els.pills, '<span class="pill pill-red">' + esc(t("web.topbar.api_conn_failed")) + "</span>");
      }
      return;
    }
    const h = state.host;
    const errChip = state.apiError
      ? ' <span class="pill pill-red">' + esc(t("web.topbar.api_sync_error")) + "</span>"
      : "";
    setHTMLIfChanged(
      els.pills,
      '<span class="pill pill-muted"><span class="status-dot host-online"></span>' +
        esc(h.hostname) +
        "</span>" +
        errChip
    );
  }

  // 2. Left Sidebar: Single root node (host name, e.g. fabrica) containing VMs sorted by ID/name
  function renderTree() {
    const h = state.host;
    const hostName = h ? h.hostname : t("web.tree.host_node");
    const hostArch = h ? h.host_arch : "";
    const hostActive = state.selectedType === "host" ? " active" : "";
    const caret = state.treeExpanded ? "▾" : "▸";

    let html =
      '<div class="tree-root' + hostActive + '" data-select="host">' +
        '<div class="tree-item-left">' +
          '<span class="tree-caret" data-toggle-tree="1">' + caret + "</span>" +
          '<span class="status-dot host-online"></span>' +
          '<span class="tree-label">' + esc(hostName) + "</span>" +
        "</div>" +
        (hostArch ? '<span class="arch-badge">' + esc(hostArch) + "</span>" : "") +
      "</div>";

    if (state.treeExpanded) {
      html += '<div class="tree-children">';
      const vms = sortedVMs();
      if (vms.length === 0) {
        html += '<div class="tree-empty">' + esc(t("web.tree.no_vms")) + "</div>";
      } else {
        for (const v of vms) {
          const isSelected = state.selectedType === "vm" && state.selectedVMID === v.vmid;
          const cls = "tree-item" + (isSelected ? " active" : "") + (v.running ? "" : " stopped-vm");
          const dotCls = v.running ? "status-dot running" : "status-dot";
          html +=
            '<div class="' + cls + '" data-select="vm" data-vmid="' + v.vmid + '">' +
              '<div class="tree-item-left">' +
                '<span class="' + dotCls + '"></span>' +
                '<span class="tree-vmid">' + esc(v.vmid_formatted) + "</span>" +
                '<span class="tree-label">' + esc(v.name) + "</span>" +
              "</div>" +
              '<span class="arch-badge">' + esc(v.arch) + "</span>" +
            "</div>";
        }
      }
      html += "</div>";
    }

    setHTMLIfChanged(els.tree, html);
  }

  function syncContextTabs(scope) {
    if (!els.tabsNav) return;
    const allowedVM = ["summary", "logs", "hardware", "options", "tasks"];
    const allowedHost = ["summary", "storage", "tasks"];
    const allowed = scope === "vm" ? allowedVM : allowedHost;
    if (allowed.indexOf(state.activeTab) === -1) {
      state.activeTab = "summary";
    }
    els.tabsNav.classList.remove("hidden");
    for (const btn of els.tabsNav.querySelectorAll(".tab-btn")) {
      const btnScope = btn.dataset.scope || "";
      const visible = !btnScope || btnScope === scope;
      btn.classList.toggle("hidden", !visible);
      btn.classList.toggle("active", visible && btn.dataset.tab === state.activeTab);
    }
  }

  // 3. Main Panel Header & Contextual Sub-Nav Tabs (PVE Node / VM Config)
  function renderToolbarAndTabs() {
    const vm = currentVM();
    if (state.selectedType === "vm" && vm) {
      if (els.selectedIcon) els.selectedIcon.textContent = "▣";
      const stPill = vm.running
        ? '<span class="pill pill-green">' + esc(t("web.status.running")) + "</span>"
        : '<span class="pill pill-muted">' + esc(t("web.status.stopped")) + "</span>";
      const archBadge = '<span class="pill pill-blue mono">' + esc(vm.arch) + " · " + esc(vm.accel) + "</span>";
      const editNameBtn =
        '<button type="button" class="btn-inline-edit" data-edit-vm-name="1" title="' +
        esc(t("web.vm.edit_name_title")) +
        '" aria-label="' +
        esc(t("web.vm.edit_name_title")) +
        '"' +
        (state.busy ? " disabled" : "") +
        ">✎</button>";

      setHTMLIfChanged(
        els.selectedLabel,
        '<span class="toolbar-vm-name" data-edit-vm-name="1" title="' +
          esc(t("web.vm.edit_name_title")) +
          '">VM ' +
          esc(vm.vmid_formatted) +
          " (" +
          esc(vm.name) +
          ")</span>" +
          editNameBtn +
          archBadge +
          stPill
      );

      if (els.vmToolbarActions) els.vmToolbarActions.classList.remove("hidden");
      els.actStart.disabled = state.busy || vm.running;
      els.actStop.disabled = state.busy || !vm.running;
      els.actStopCaret.disabled = state.busy || !vm.running;
      els.actConsole.disabled = state.busy || !vm.running;
      els.actConsole.title = vm.running
        ? t("web.toolbar.connect_running_title")
        : t("web.toolbar.connect_stopped_title");
      els.actDelete.disabled = state.busy;

      syncContextTabs("vm");
      return;
    }

    if (els.selectedIcon) els.selectedIcon.textContent = "☰";
    if (els.vmToolbarActions) els.vmToolbarActions.classList.add("hidden");
    els.actStart.disabled = true;
    els.actStop.disabled = true;
    els.actStopCaret.disabled = true;
    els.actConsole.disabled = true;
    els.actDelete.disabled = true;
    syncContextTabs("host");

    const h = state.host;
    setHTMLIfChanged(
      els.selectedLabel,
      esc(h ? t("web.toolbar.host_label", { hostname: h.hostname, arch: h.host_arch }) : t("web.tree.host_node"))
    );
  }

  function renderContent() {
    if (state.selectedType === "vm") {
      const vm = currentVM();
      if (!vm) return;
      if (state.activeTab === "hardware") {
        renderVMHardware(vm);
      } else if (state.activeTab === "options") {
        renderVMOptions(vm);
      } else if (state.activeTab === "logs") {
        renderVMLogs(vm);
      } else if (state.activeTab === "tasks") {
        renderTaskHistoryPanel(vm);
      } else {
        renderVMSummary(vm);
      }
      return;
    }
    if (state.activeTab === "storage") {
      renderHostStorageView();
    } else if (state.activeTab === "tasks") {
      renderTaskHistoryPanel(null);
    } else {
      renderHostView();
    }
  }

  function renderHostView() {
    const h = state.host;
    if (!h) {
      if (state.apiError) {
        const changed = setContentView("host-error:" + state.lang,
          '<div class="panel">' +
            '<div class="panel-header"><span style="color:var(--red-text);">' + esc(t("web.host.backend_unreachable")) + "</span></div>" +
            '<div class="panel-body">' +
              '<p style="margin-top:0;">' + esc(state.apiError) + "</p>" +
              '<button type="button" class="btn btn-primary" id="btn-retry-host">↻ ' + esc(t("web.host.retry_connection")) + "</button>" +
            "</div>" +
          "</div>"
        );
        if (changed) {
          const retryBtn = document.getElementById("btn-retry-host");
          if (retryBtn) retryBtn.addEventListener("click", () => refreshAll(false));
        }
        return;
      }
      setContentView("host-loading:" + state.lang, '<div class="panel"><div class="panel-body">' + esc(t("web.common.loading")) + "</div></div>");
      return;
    }

    const cpuRatio = Number(h.cpu || 0);
    const cpuLabel = t("web.vm.cpu_of", { pct: (cpuRatio * 100).toFixed(1), cpus: h.cpus || 1 });
    const maxMem = Number(h.maxmem || 0);
    const usedMem = Number(h.mem || 0);
    const memRatio = maxMem > 0 ? usedMem / maxMem : 0;
    const memLabel = maxMem > 0
      ? t("web.vm.usage_of", { pct: (memRatio * 100).toFixed(1), used: formatBytes(usedMem), max: formatBytes(maxMem) })
      : "-";

    const kvmDesc = h.kvm_available
      ? (t("web.host.kvm_active_val") + " (" + t("web.host.kvm_rw", { device: h.kvm_device }) + ")")
      : (t("web.topbar.tcg_fallback") + " (" + t("web.host.kvm_not_accessible", { device: h.kvm_device }) + ")");
    const activeVMs = state.vms.filter((v) => v.running).length;

    const archList = Array.isArray(h.archs) ? h.archs : [];
    let rows = "";
    for (const a of archList) {
      const rangeStr = String(a.vmid_min).padStart(2, "0") + "–" + String(a.vmid_max).padStart(2, "0");
      const accBadge = a.accel === "KVM"
        ? '<span class="pill pill-green">KVM</span>'
        : '<span class="pill pill-blue">TCG</span>';
      const rtBadge = a.runtime_ready
        ? '<span class="pill pill-green">' + esc(a.runtime_source === "local" ? t("web.runtime.isolated") : t("web.runtime.system")) + "</span>"
        : '<span class="pill pill-red">' + esc(t("web.runtime.missing")) + "</span>";
      const nativeTag = a.native_host ? ' <span class="pill pill-amber">' + esc(t("web.host.host_badge")) + "</span>" : "";

      rows +=
        "<tr>" +
          '<td class="mono"><strong>' + esc(a.name) + "</strong>" + nativeTag + "</td>" +
          '<td class="mono">' + rangeStr + "</td>" +
          '<td class="mono">' + esc(a.qemu_bin) + "</td>" +
          "<td>" + accBadge + ' <span class="mono" style="color:var(--text-muted);">' + esc(a.machine) + " / " + esc(a.cpu) + "</span></td>" +
          "<td>" + rtBadge + "</td>" +
          '<td><button type="button" class="btn btn-sm btn-primary" data-create-arch="' + esc(a.name) + '">' + esc(t("web.toolbar.create_vm")) + "</button></td>" +
        "</tr>";
    }

    setContentView("host:" + state.lang,
      '<div class="summary-grid">' +
        '<div class="panel">' +
          '<div class="panel-header"><span>' + esc(h.hostname) + ' — Status</span><span class="panel-header-meta mono">' + esc(h.host_arch) + "</span></div>" +
          '<div class="status-list">' +
            '<div class="status-row"><div class="status-key">' + esc(t("web.vm.uptime")) + '</div><div class="status-val mono">' + esc(formatUptime(h.uptime)) + "</div></div>" +
            '<div class="status-row"><div class="status-key">' + esc(t("web.vm.cpu_usage")) + '</div><div class="status-val">' + buildGaugeHTML(cpuRatio, cpuLabel) + "</div></div>" +
            '<div class="status-row"><div class="status-key">' + esc(t("web.vm.mem_usage")) + '</div><div class="status-val">' + buildGaugeHTML(memRatio, memLabel) + "</div></div>" +
          "</div>" +
        "</div>" +
        '<div class="panel">' +
          '<div class="panel-header"><span>' + esc(t("web.host.card_workspace")) + "</span></div>" +
          '<div class="status-list">' +
            '<div class="status-row"><div class="status-key">' + esc(t("web.host.card_arch")) + '</div><div class="status-val mono">' + esc(h.host_arch) + " (" + h.cpus + " CPU)</div></div>" +
            '<div class="status-row"><div class="status-key">' + esc(t("web.host.card_kvm")) + '</div><div class="status-val">' + esc(kvmDesc) + "</div></div>" +
            '<div class="status-row"><div class="status-key">' + esc(t("web.host.card_vms")) + '</div><div class="status-val mono">' + activeVMs + " / " + state.vms.length + "</div></div>" +
            '<div class="status-row"><div class="status-key">' + esc(t("web.host.card_workspace")) + '</div><div class="status-val mono">' + esc(h.lab_dir) + "</div></div>" +
          "</div>" +
        "</div>" +
      "</div>" +
      '<div class="panel">' +
        '<div class="panel-header"><span>' + esc(t("web.host.arch_panel_title")) + '</span><span class="panel-header-meta">' + esc(t("web.host.arch_panel_sub")) + "</span></div>" +
        '<table class="pve-table">' +
          "<thead><tr>" +
            "<th>" + esc(t("web.host.col_arch")) + "</th>" +
            "<th>" + esc(t("web.host.col_vmid_range")) + "</th>" +
            "<th>" + esc(t("web.host.col_qemu_bin")) + "</th>" +
            "<th>" + esc(t("web.host.col_accel")) + "</th>" +
            "<th>" + esc(t("web.host.col_runtime")) + "</th>" +
            "<th>" + esc(t("web.host.col_actions")) + "</th>" +
          "</tr></thead>" +
          "<tbody>" + rows + "</tbody>" +
        "</table>" +
      "</div>"
    );
  }

  // Tab 1: Summary (status, architecture, uptime, CPU, RAM, disk size default 16G, SSH port/command, quick stats bars)
  function updateVMSummaryDynamic(vm) {
    const statusBox = document.getElementById("vm-summary-status-list");
    const accessBox = document.getElementById("vm-summary-access-list");
    const titleLeft = document.getElementById("vm-summary-header-left");
    if (!statusBox || !accessBox || !titleLeft) return;

    const statusBadge = vm.running
      ? '<span class="pill pill-green"><span class="status-dot running"></span>' + esc(t("web.status.running_pid", { pid: vm.pid })) + "</span>"
      : '<span class="pill pill-muted"><span class="status-dot"></span>' + esc(t("web.status.stopped")) + "</span>";

    const cpusCount = vm.cpus || vm.smp || 1;
    const cpuModel = vm.cpu_model || "";
    const cpuRatio = vm.running ? Number(vm.cpu || 0) : 0;
    const cpuText = t("web.vm.cpu_of", { pct: (cpuRatio * 100).toFixed(1), cpus: cpusCount });

    const maxMem = Number(vm.maxmem || 0);
    const usedMem = vm.running ? Number(vm.mem || 0) : 0;
    const memRatio = maxMem > 0 ? usedMem / maxMem : 0;
    const memText = maxMem > 0
      ? t("web.vm.usage_of", { pct: (memRatio * 100).toFixed(1), used: formatBytes(usedMem), max: formatBytes(maxMem) + " (" + vm.ram + ")" })
      : vm.ram;

    const maxDisk = Number(vm.maxdisk || 0);
    const usedDisk = Number(vm.disk !== undefined ? vm.disk : vm.disk_bytes || 0);
    const diskRatio = maxDisk > 0 ? Math.min(1, usedDisk / maxDisk) : 0;
    const diskText = maxDisk > 0
      ? t("web.vm.usage_of", { pct: (diskRatio * 100).toFixed(1), used: vm.has_disk ? formatBytes(usedDisk) : "0 B", max: vm.disk_size || "16G" })
      : (vm.disk_size || "16G");

    setHTMLIfChanged(titleLeft, esc(t("web.vm.summary_title", { vmid: vm.vmid_formatted, name: vm.name })));

    setHTMLIfChanged(statusBox,
      '<div class="status-row"><div class="status-key">' + esc(t("web.vm.card_status")) + '</div><div class="status-val">' + statusBadge + "</div></div>" +
      '<div class="status-row"><div class="status-key">' + esc(t("web.create.arch")) + '</div><div class="status-val mono"><strong>' + esc(vm.arch) + "</strong> (" + esc(vm.accel) + " · " + esc(vm.machine) + (cpuModel ? " / " + esc(cpuModel) : "") + ")</div></div>" +
      '<div class="status-row"><div class="status-key">' + esc(t("web.vm.uptime")) + '</div><div class="status-val mono">' + esc(vm.running ? formatUptime(vm.uptime) : "-") + "</div></div>" +
      '<div class="status-row"><div class="status-key">' + esc(t("web.vm.cpu_usage")) + '</div><div class="status-val">' + buildGaugeHTML(cpuRatio, cpuText) + "</div></div>" +
      '<div class="status-row"><div class="status-key">' + esc(t("web.vm.mem_usage")) + '</div><div class="status-val">' + buildGaugeHTML(memRatio, memText) + "</div></div>" +
      '<div class="status-row"><div class="status-key">' + esc(t("web.vm.bootdisk_size")) + '</div><div class="status-val">' + buildGaugeHTML(diskRatio, diskText) + "</div></div>"
    );

    const nodeName = (state.host && state.host.hostname) || "localhost";
    const sshHost = vm.ssh_bind && vm.ssh_bind !== "0.0.0.0" ? vm.ssh_bind : "127.0.0.1";
    const sshUser = vm.ssh_user || (state.host && state.host.default_ssh_user) || "artisan";
    const sshCmd = "ssh -p " + vm.ssh_port + " " + sshUser + "@" + sshHost;
    const spiceHost = vm.spice_host && vm.spice_host !== "0.0.0.0" ? vm.spice_host : "127.0.0.1";
    const spiceURL = spiceEndpointURL(vm);
    const effectiveISO = getEffectiveVMISO(vm);
    const diskPathLabel = vm.disk_file || ("vms/" + vm.vmid + "/disk.qcow2");
    const spiceHTML = vm.running
      ? '<a class="btn btn-sm btn-primary" href="' + esc(spiceURL) + '" data-spice-link="1">' + esc(t("web.vm.open_spice_vv")) + '</a> <span class="mono" style="color:var(--text-muted);">' + esc(spiceHost) + ":" + vm.spice_port + "</span>"
      : '<span class="mono" style="color:var(--text-muted);">' + esc(t("web.vm.spice_stopped_sub", { host: spiceHost, port: vm.spice_port })) + "</span>";

    const changed = setHTMLIfChanged(accessBox,
      '<div class="status-row"><div class="status-key">' + esc(t("web.vm.node")) + '</div><div class="status-val mono">' + esc(nodeName) + "</div></div>" +
      '<div class="status-row"><div class="status-key">' + esc(t("web.vm.field_vmid")) + '</div><div class="status-val mono">' + esc(vm.vmid_formatted) + "</div></div>" +
      '<div class="status-row"><div class="status-key">' + esc(t("web.vm.field_name")) + '</div><div class="status-val">' +
        '<div class="hw-val-cell"><strong class="mono">' + esc(vm.name) + '</strong>' +
        '<button type="button" class="btn btn-sm" data-edit-vm-name="1"' + (state.busy ? " disabled" : "") + ">" + esc(t("web.hw.edit")) + "</button></div>" +
      "</div></div>" +
      '<div class="status-row"><div class="status-key">' + esc(t("web.create.disk")) + '</div><div class="status-val mono"><strong>' + esc(vm.disk_size || "16G") + '</strong> <span style="color:var(--text-muted);">(' + esc(diskPathLabel) + ")</span></div></div>" +
      '<div class="status-row"><div class="status-key">' + esc(t("web.vm.field_iso")) + '</div><div class="status-val mono">' + esc(effectiveISO || t("web.vm.iso_none_uefi")) + "</div></div>" +
      '<div class="status-row"><div class="status-key">' + esc(t("web.vm.ssh_port")) + '</div><div class="status-val mono">:' + vm.ssh_port + ' <span style="color:var(--text-muted);">(' + esc(sshHost) + ":" + vm.ssh_port + " → :22)</span></div></div>" +
      '<div class="status-row"><div class="status-key">' + esc(t("web.vm.ssh_command")) + '</div><div class="status-val">' +
        '<div class="inline-copy-box"><code class="mono">' + esc(sshCmd) + '</code>' +
        '<button type="button" class="btn btn-sm" data-copy-cmd="' + esc(sshCmd) + '">' + esc(t("web.common.copy")) + "</button></div>" +
      "</div></div>" +
      '<div class="status-row"><div class="status-key">' + esc(t("web.vm.field_spice_viewer")) + '</div><div class="status-val">' + spiceHTML + "</div></div>"
    );

    if (changed) {
      accessBox.querySelectorAll("[data-copy-cmd]").forEach((btn) => {
        btn.addEventListener("click", () => copyText(btn.getAttribute("data-copy-cmd"), btn));
      });
    }
  }

  function renderVMSummary(vm) {
    const viewKey = "vm-summary:" + vm.vmid + ":" + state.lang;
    if (
      els.content.dataset.viewKey !== viewKey ||
      !document.getElementById("vm-summary-status-list") ||
      !document.getElementById("vm-summary-access-list")
    ) {
      els.content.dataset.viewKey = viewKey;
      els.content._lastHTML = null;
      els.content.innerHTML =
        '<div class="summary-grid">' +
          '<div class="panel">' +
            '<div class="panel-header"><span id="vm-summary-header-left"></span></div>' +
            '<div class="status-list" id="vm-summary-status-list"></div>' +
          "</div>" +
          '<div class="panel">' +
            '<div class="panel-header"><span>' + esc(t("web.vm.guest_info_title")) + "</span></div>" +
            '<div class="status-list" id="vm-summary-access-list"></div>' +
          "</div>" +
        "</div>";
    }
    updateVMSummaryDynamic(vm);
  }

  // Tab 2: Hardware (clean key/value table of VM specs with live CD-ROM hot-swap support)
  function renderVMHardware(vm) {
    const effectiveISO = getEffectiveVMISO(vm);
    const diskLabel = vm.disk_file || ("vms/" + vm.vmid + "/disk.qcow2");
    const cfgLabel = vm.config_file || ("qemu-server/" + vm.vmid + ".conf");
    const nvramState = vm.has_nvram ? t("web.hw.nvram_present") : t("web.hw.nvram_auto");
    const sockets = vm.sockets || 1;
    const cores = vm.cores || vm.smp || 4;
    const cpuModel = vm.cpu_model || "default";
    const maxMemStr = vm.maxmem ? (formatBytes(vm.maxmem) + " (" + vm.ram + ")") : vm.ram;
    const bootSpec = vm.boot || "order=ide2;scsi0";
    const sshHost = vm.ssh_bind && vm.ssh_bind !== "0.0.0.0" ? vm.ssh_bind : "127.0.0.1";

    const specs = [
      {
        key: "name",
        canEdit: true,
        liveEditable: true,
        label: t("web.vm.field_name"),
        value: vm.name,
      },
      {
        key: "cores",
        canEdit: true,
        liveEditable: false,
        label: t("web.hw.processors"),
        value: (sockets * cores) + " (" + sockets + " socket, " + cores + " cores) [" + cpuModel + "] · " + vm.accel,
      },
      {
        key: "memory",
        canEdit: true,
        liveEditable: false,
        label: t("web.hw.memory"),
        value: maxMemStr,
      },
      {
        key: "disk",
        canEdit: true,
        liveEditable: false,
        label: t("web.hw.hard_disk"),
        value: diskLabel + ", format=qcow2, size=" + (vm.disk_size || "16G") + " (" + t("web.vm.allocated", { size: formatBytes(vm.disk_bytes) }) + ")",
      },
      {
        key: "net0",
        canEdit: true,
        liveEditable: false,
        label: t("web.hw.network"),
        value: "virtio-net-pci, user/slirp, hostfwd=tcp:" + sshHost + ":" + vm.ssh_port + "-:22",
      },
      {
        key: "iso",
        canEdit: true,
        liveEditable: true,
        label: t("web.hw.cdrom"),
        value: (effectiveISO ? (effectiveISO + ",media=cdrom") : "none,media=cdrom") + " (bus=" + vm.cdrom_bus + ")",
      },
      {
        key: "bios",
        canEdit: true,
        liveEditable: false,
        label: t("web.hw.bios"),
        value: "OVMF (UEFI EDK2, nvram.fd " + nvramState + ") · " + bootSpec,
      },
      {
        key: "vga",
        canEdit: false,
        liveEditable: false,
        label: t("web.hw.display"),
        value: vm.display_device + " (" + vm.display_res + "), SPICE " + vm.spice_host + ":" + vm.spice_port,
      },
      {
        key: "machine",
        canEdit: false,
        liveEditable: false,
        label: t("web.hw.machine"),
        value: vm.machine,
      },
    ];

    const canEditSpecNow = (s) => Boolean(s && s.canEdit && (!vm.running || s.liveEditable));

    if (!specs.some((s) => s.key === state.selectedHWKey && canEditSpecNow(s))) {
      state.selectedHWKey = "name";
    }

    let rowsHTML = "";
    for (const item of specs) {
      const isSel = item.key === state.selectedHWKey;
      const itemEditableNow = canEditSpecNow(item);
      const itemBtnEnabled = itemEditableNow && !state.busy;
      const rowCls =
        (itemEditableNow ? "hw-row-editable" : "") +
        (isSel ? " selected" : "");

      let actionsHTML = "";
      if (item.key === "iso") {
        const isoBtnLabel = effectiveISO ? t("web.hw.change_iso") : t("web.hw.insert_iso");
        const ejectDisabled = state.busy || !effectiveISO;
        actionsHTML =
          '<div class="hw-row-actions">' +
            '<button type="button" class="btn btn-sm" data-hw-edit="iso"' + (state.busy ? " disabled" : "") + ">" + esc(isoBtnLabel) + "</button>" +
            '<button type="button" class="btn btn-sm" data-hw-eject="iso"' + (ejectDisabled ? " disabled" : "") + ">" + esc(t("web.hw.eject")) + "</button>" +
          "</div>";
      } else if (item.canEdit) {
        actionsHTML =
          '<button type="button" class="btn btn-sm" data-hw-edit="' + esc(item.key) + '"' + (itemBtnEnabled ? "" : " disabled") + ">" + esc(t("web.hw.edit")) + "</button>";
      }

      rowsHTML +=
        '<tr class="' + rowCls.trim() + '" data-hw-row="' + esc(item.key) + '" data-hw-editable="' + (itemEditableNow ? "1" : "0") + '">' +
          '<td class="kv-key">' + esc(item.label) + "</td>" +
          '<td class="mono"><div class="hw-val-cell"><span>' + esc(item.value) + "</span>" + actionsHTML + "</div></td>" +
        "</tr>";
    }

    const hintText = vm.running ? t("web.hw.live_cdrom_hint") : t("web.hw.edit_hint");
    const selectedSpec = specs.find((s) => s.key === state.selectedHWKey);
    const topEditDisabled = state.busy || !canEditSpecNow(selectedSpec);
    const topEditLabel =
      selectedSpec && selectedSpec.key === "iso"
        ? (effectiveISO ? t("web.hw.change_iso") : t("web.hw.insert_iso"))
        : t("web.hw.edit");
    const topEjectBtnHTML =
      selectedSpec && selectedSpec.key === "iso"
        ? '<button type="button" class="btn btn-sm" id="btn-hw-top-eject"' + (state.busy || !effectiveISO ? " disabled" : "") + ">" + esc(t("web.hw.eject")) + "</button>"
        : "";

    const changed = setContentView(
      "vm-hardware:" + vm.vmid + ":" + state.lang,
      '<div class="panel">' +
        '<div class="panel-header">' +
          '<span>' + esc(t("web.hw.title", { vmid: vm.vmid_formatted })) + "</span>" +
          '<span class="panel-header-meta mono">' + esc(cfgLabel) + "</span>" +
        "</div>" +
        '<div class="hw-toolbar">' +
          '<div class="hw-row-actions">' +
            '<button type="button" class="btn btn-sm btn-primary" id="btn-hw-top-edit"' + (topEditDisabled ? " disabled" : "") + ">" + esc(topEditLabel) + "</button>" +
            topEjectBtnHTML +
          "</div>" +
          '<span class="panel-header-meta">' + esc(hintText) + "</span>" +
        "</div>" +
        '<table class="pve-table"><tbody id="hw-tbody">' + rowsHTML + "</tbody></table>" +
      "</div>"
    );

    if (changed) {
      const topEdit = document.getElementById("btn-hw-top-edit");
      if (topEdit) {
        topEdit.addEventListener("click", () => {
          const cur = currentVM();
          if (cur && (!cur.running || state.selectedHWKey === "iso" || state.selectedHWKey === "name")) {
            openHardwareEditModal(cur, state.selectedHWKey);
          }
        });
      }
      const topEject = document.getElementById("btn-hw-top-eject");
      if (topEject) {
        topEject.addEventListener("click", () => {
          const cur = currentVM();
          if (cur) ejectVMISO(cur);
        });
      }
      const tbody = document.getElementById("hw-tbody");
      if (tbody) {
        tbody.addEventListener("click", (ev) => {
          const ejectBtn = ev.target.closest("[data-hw-eject]");
          if (ejectBtn) {
            state.selectedHWKey = "iso";
            const cur = currentVM();
            if (cur) ejectVMISO(cur);
            return;
          }
          const btn = ev.target.closest("[data-hw-edit]");
          if (btn) {
            const key = btn.getAttribute("data-hw-edit");
            state.selectedHWKey = key;
            const cur = currentVM();
            if (cur && (!cur.running || key === "iso" || key === "name")) {
              openHardwareEditModal(cur, key);
            }
            return;
          }
          const tr = ev.target.closest("[data-hw-row]");
          if (tr && tr.getAttribute("data-hw-editable") === "1") {
            state.selectedHWKey = tr.getAttribute("data-hw-row");
            renderVMHardware(currentVM() || vm);
          }
        });
        tbody.addEventListener("dblclick", (ev) => {
          const tr = ev.target.closest("[data-hw-row]");
          if (!tr || tr.getAttribute("data-hw-editable") !== "1") return;
          const key = tr.getAttribute("data-hw-row");
          state.selectedHWKey = key;
          const cur = currentVM();
          if (cur && (!cur.running || key === "iso" || key === "name")) {
            openHardwareEditModal(cur, key);
          }
        });
      }
    }
  }

  async function ejectVMISO(vm) {
    if (!vm || state.busy) return;
    state.busy = true;
    renderToolbarAndTabs();
    renderContent();
    try {
      const node = encodeURIComponent(activeNodeName());
      await apiJSON("/api2/json/nodes/" + node + "/qemu/" + vm.vmid_formatted + "/config", {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ ide2: "none" }),
      });
      state.vmISOSelection[vm.vmid] = { value: "", dirty: false, promise: null };
      showBanner(t("web.banner.iso_ejected", { vmid: vm.vmid_formatted }), false);
      await refreshAll(true);
    } catch (err) {
      showBanner(t("web.err.eject_iso", { vmid: vm.vmid_formatted, err: err.message }), true);
    } finally {
      state.busy = false;
      renderToolbarAndTabs();
      renderContent();
    }
  }

  function openHardwareEditModal(vm, hwKey) {
    if (!vm || (vm.running && hwKey !== "iso" && hwKey !== "name")) return;
    let itemTitle = "";
    let fieldsHTML = "";

    if (hwKey === "name") {
      itemTitle = t("web.vm.field_name");
      const defaultName = "vm-" + vm.vmid_formatted;
      fieldsHTML =
        '<div class="form-group">' +
          "<label>" + esc(t("web.vm.field_name")) + "</label>" +
          '<input type="text" class="form-control" name="name" id="hw-edit-name" value="' +
            esc(vm.name || "") +
            '" placeholder="' +
            esc(defaultName) +
            '" pattern="[A-Za-z0-9][A-Za-z0-9._-]{0,63}">' +
          '<div class="field-hint">' + esc(t("web.vm.name_hint", { vmid: vm.vmid_formatted })) + "</div>" +
        "</div>";
    } else if (hwKey === "cores") {
      itemTitle = t("web.hw.processors");
      fieldsHTML =
        '<div class="form-group">' +
          "<label>" + esc(t("web.create.smp")) + "</label>" +
          '<input type="number" class="form-control" name="smp" min="1" max="64" required value="' + esc(vm.smp || 4) + '">' +
        "</div>";
    } else if (hwKey === "memory") {
      itemTitle = t("web.hw.memory");
      fieldsHTML =
        '<div class="form-group">' +
          "<label>" + esc(t("web.create.ram")) + " (e.g. 2G, 4G, 8G, 2048M)</label>" +
          '<input type="text" class="form-control" name="ram" required value="' + esc(vm.ram || "4G") + '">' +
        "</div>";
    } else if (hwKey === "disk") {
      itemTitle = t("web.hw.hard_disk");
      fieldsHTML =
        '<div class="form-group">' +
          "<label>" + esc(t("web.hw.disk_grow_hint")) + "</label>" +
          '<input type="text" class="form-control" name="disk_size" required value="' + esc(vm.disk_size || "16G") + '">' +
        "</div>";
    } else if (hwKey === "iso") {
      itemTitle = t("web.hw.cdrom");
      const currentISO = getEffectiveVMISO(vm);
      const opts = buildISOOptionsHTML(state.isos, currentISO, t("web.create.no_iso"));
      fieldsHTML =
        '<div class="form-group">' +
          "<label>" + esc(t("web.vm.field_iso")) + "</label>" +
          '<select class="form-control" name="iso" id="hw-edit-iso">' + opts + "</select>" +
        "</div>";
    } else if (hwKey === "net0") {
      itemTitle = t("web.hw.network");
      fieldsHTML =
        '<div class="form-group">' +
          "<label>" + esc(t("web.vm.ssh_port")) + " (1024–65535)</label>" +
          '<input type="number" class="form-control" name="ssh_port" min="1024" max="65535" required value="' + esc(vm.ssh_port) + '">' +
        "</div>";
    } else if (hwKey === "bios") {
      itemTitle = t("web.hw.bios");
      const curBoot = (vm.boot || "order=ide2;scsi0").indexOf("scsi0;ide2") !== -1 ? "order=scsi0;ide2" : "order=ide2;scsi0";
      fieldsHTML =
        '<div class="form-group">' +
          "<label>" + esc(t("web.hw.boot_order")) + "</label>" +
          '<select class="form-control" name="boot">' +
            '<option value="order=ide2;scsi0"' + (curBoot === "order=ide2;scsi0" ? " selected" : "") + ">" + esc(t("web.hw.boot_iso_first")) + "</option>" +
            '<option value="order=scsi0;ide2"' + (curBoot === "order=scsi0;ide2" ? " selected" : "") + ">" + esc(t("web.hw.boot_disk_first")) + "</option>" +
          "</select>" +
        "</div>";
    } else {
      return;
    }

    const hasCurrentISO = hwKey === "iso" && Boolean(getEffectiveVMISO(vm));
    const modalEjectBtn = hasCurrentISO
      ? '<button type="button" class="btn" id="modal-eject-iso">' + esc(t("web.hw.eject")) + "</button>"
      : "";

    openModal(
      t("web.hw.edit_title", { item: itemTitle, vmid: vm.vmid_formatted }),
      '<form id="form-hw-edit">' +
        fieldsHTML +
        '<div class="modal-actions">' +
          '<button type="button" class="btn" id="modal-cancel">' + esc(t("web.common.cancel")) + "</button>" +
          modalEjectBtn +
          '<button type="submit" class="btn btn-primary">' + esc(t("web.hw.save")) + "</button>" +
        "</div>" +
      "</form>"
    );

    const isoSel = document.getElementById("hw-edit-iso");
    if (isoSel) {
      isoSel.value = getEffectiveVMISO(vm);
    }
    const nameInput = document.getElementById("hw-edit-name");
    if (nameInput) {
      nameInput.focus();
      nameInput.select();
    }

    document.getElementById("modal-cancel").addEventListener("click", closeModal);
    const modalEject = document.getElementById("modal-eject-iso");
    if (modalEject) {
      modalEject.addEventListener("click", () => {
        closeModal();
        ejectVMISO(vm);
      });
    }
    document.getElementById("form-hw-edit").addEventListener("submit", async (ev) => {
      ev.preventDefault();
      const fd = new FormData(ev.target);
      const payload = {};
      if (hwKey === "name") payload.name = String(fd.get("name") || "").trim();
      else if (hwKey === "cores") payload.smp = Number(fd.get("smp"));
      else if (hwKey === "memory") payload.ram = String(fd.get("ram") || "").trim();
      else if (hwKey === "disk") payload.disk_size = String(fd.get("disk_size") || "").trim();
      else if (hwKey === "iso") payload.iso = normalizeISOValue(fd.get("iso") || "", state.isos);
      else if (hwKey === "net0") payload.ssh_port = Number(fd.get("ssh_port"));
      else if (hwKey === "bios") payload.boot = String(fd.get("boot") || "").trim();

      closeModal();
      state.busy = true;
      renderToolbarAndTabs();
      renderContent();
      try {
        const node = encodeURIComponent(activeNodeName());
        await apiJSON("/api2/json/nodes/" + node + "/qemu/" + vm.vmid_formatted + "/config", {
          method: "PUT",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(payload),
        });
        if (hwKey === "name") {
          const savedName = payload.name || ("vm-" + vm.vmid_formatted);
          showBanner(t("web.banner.renamed", { vmid: vm.vmid_formatted, name: savedName }), false);
        } else if (hwKey === "iso") {
          const savedISO = normalizeISOValue(payload.iso, state.isos);
          state.vmISOSelection[vm.vmid] = { value: savedISO, dirty: false, promise: null };
          showBanner(
            savedISO
              ? t("web.banner.iso_set", { vmid: vm.vmid_formatted, iso: savedISO })
              : t("web.banner.iso_ejected", { vmid: vm.vmid_formatted }),
            false
          );
        } else {
          showBanner(t("web.hw.updated", { vmid: vm.vmid_formatted }), false);
        }
        await refreshAll(true);
      } catch (err) {
        showBanner(
          hwKey === "iso"
            ? t("web.err.save_iso", { vmid: vm.vmid_formatted, err: err.message })
            : t("web.err.update_hw", { vmid: vm.vmid_formatted, err: err.message }),
          true
        );
      } finally {
        state.busy = false;
        renderToolbarAndTabs();
        renderContent();
      }
    });
  }

  // Tab 3: Logs (live/recent QEMU & boot logs)
  function renderVMLogs(vm) {
    const logObj = state.logsCache;
    const content = logObj && logObj.exists
      ? (logObj.content || t("web.console.empty_log"))
      : t("web.console.no_log", { vmid: vm.vmid_formatted, file: vm.log_file });

    const viewKey = "vm-logs:" + vm.vmid + ":" + state.lang;
    let pre = document.getElementById("log-pre");
    if (els.content.dataset.viewKey !== viewKey || !pre) {
      els.content.dataset.viewKey = viewKey;
      els.content._lastHTML = null;
      els.content.innerHTML =
        '<div class="panel log-panel">' +
          '<div class="panel-header">' +
            '<span>' + esc(t("web.console.title")) + ' — <code class="mono" style="color:var(--text);">' + esc(vm.log_file) + "</code></span>" +
            '<div style="display:flex;gap:8px;align-items:center;">' +
              '<label style="font-size:12px;font-weight:400;color:var(--text-muted);display:flex;align-items:center;gap:4px;cursor:pointer;">' +
                '<input type="checkbox" id="chk-log-follow"' + (state.autoRefreshLogs ? " checked" : "") + "> " + esc(t("web.console.auto_refresh")) +
              "</label>" +
              '<button type="button" class="btn btn-sm" id="btn-reload-log">' + esc(t("web.console.reload_log")) + "</button>" +
            "</div>" +
          "</div>" +
          '<pre class="log-pre" id="log-pre"></pre>' +
        "</div>";

      pre = document.getElementById("log-pre");
      document.getElementById("chk-log-follow").addEventListener("change", (ev) => {
        state.autoRefreshLogs = ev.target.checked;
      });
      document.getElementById("btn-reload-log").addEventListener("click", async () => {
        await loadCurrentLogs();
        const cur = currentVM();
        if (cur && state.activeTab === "logs") renderVMLogs(cur);
      });
    }

    if (pre && pre.textContent !== content) {
      pre.textContent = content;
      pre.scrollTop = pre.scrollHeight;
    }
  }

  // Host ISO Storage View (PVE Storage Browser for local-iso)
  function renderHostStorageView() {
    const isos = Array.isArray(state.isos) ? state.isos : [];
    let bodyHTML = "";
    if (isos.length === 0) {
      bodyHTML =
        '<tr><td colspan="5" style="color:var(--text-muted);font-style:italic;">' +
          esc(t("web.storage.empty")) +
        "</td></tr>";
    } else {
      for (const iso of isos) {
        const archHint = iso.arch_hint || "";
        const archBadge = archHint
          ? '<span class="pill pill-blue mono">' + esc(archHint) + "</span>"
          : '<span class="pill pill-muted">' + esc(t("web.storage.multi_unknown")) + "</span>";
        const modStr = iso.ctime ? formatTimestamp(iso.ctime) : (iso.mod_time || "-");
        bodyHTML +=
          "<tr>" +
            '<td class="mono"><strong>' + esc(iso.name || iso.rel_path) + "</strong></td>" +
            "<td>" + archBadge + "</td>" +
            '<td class="mono">' + esc(iso.size_human || formatBytes(iso.size_bytes || iso.size || 0)) + "</td>" +
            '<td class="mono">' + esc(modStr) + "</td>" +
            "<td>" +
              '<button type="button" class="btn btn-sm btn-primary" data-create-with-iso="' + esc(iso.rel_path) + '" data-iso-arch="' + esc(archHint) + '">' +
                esc(t("web.storage.create_with_iso")) +
              "</button>" +
            "</td>" +
          "</tr>";
      }
    }

    setContentView(
      "host-storage:" + state.lang,
      '<div class="panel">' +
        '<div class="panel-header">' +
          '<span>' + esc(t("web.storage.panel_title")) + "</span>" +
          '<span class="panel-header-meta">' + esc(t("web.storage.files_count", { count: isos.length })) + "</span>" +
        "</div>" +
        '<table class="pve-table">' +
          "<thead><tr>" +
            "<th>" + esc(t("web.storage.col_iso")) + "</th>" +
            "<th>" + esc(t("web.storage.col_arch")) + "</th>" +
            "<th>" + esc(t("web.storage.col_size")) + "</th>" +
            "<th>" + esc(t("web.storage.col_modified")) + "</th>" +
            "<th>" + esc(t("web.storage.col_actions")) + "</th>" +
          "</tr></thead>" +
          "<tbody>" + bodyHTML + "</tbody>" +
        "</table>" +
      "</div>"
    );
  }

  // VM Options Tab (PVE.qemu.Options style: Name, Boot Order, SSH Port, Architecture/QEMU)
  function renderVMOptions(vm) {
    const bootSpec = vm.boot || "order=ide2;scsi0";
    const bootHuman = bootSpec.indexOf("scsi0;ide2") !== -1
      ? t("web.hw.boot_disk_first")
      : t("web.hw.boot_iso_first");
    const sshHost = vm.ssh_bind && vm.ssh_bind !== "0.0.0.0" ? vm.ssh_bind : "127.0.0.1";
    const cfgLabel = vm.config_file || ("qemu-server/" + vm.vmid + ".conf");

    const rows = [
      { key: "name", live: true, canEdit: true, label: t("web.vm.field_name"), value: vm.name },
      { key: "bios", live: false, canEdit: true, label: t("web.hw.boot_order"), value: bootHuman },
      { key: "net0", live: false, canEdit: true, label: t("web.vm.ssh_port"), value: sshHost + ":" + vm.ssh_port + " → :22" },
      { key: "", live: false, canEdit: false, label: t("web.vm.field_arch_profile"), value: vm.arch + " / " + (vm.profile || vm.name) + " (" + vm.accel + ")" },
      { key: "", live: false, canEdit: false, label: t("web.vm.field_qemu_bin"), value: vm.qemu_bin || "-" },
    ];

    let rowsHTML = "";
    for (const r of rows) {
      const editableNow = Boolean(r.canEdit && (!vm.running || r.live));
      const editBtn = r.canEdit
        ? '<button type="button" class="btn btn-sm" data-opt-edit="' + esc(r.key) + '"' + (editableNow && !state.busy ? "" : " disabled") + ">" + esc(t("web.hw.edit")) + "</button>"
        : "";
      rowsHTML +=
        '<tr class="' + (editableNow ? "hw-row-editable" : "") + '" data-opt-row="' + esc(r.key) + '" data-opt-editable="' + (editableNow ? "1" : "0") + '">' +
          '<td class="kv-key">' + esc(r.label) + "</td>" +
          '<td class="mono"><div class="hw-val-cell"><span>' + esc(r.value) + "</span>" + editBtn + "</div></td>" +
        "</tr>";
    }

    const hintText = vm.running ? t("web.hw.live_cdrom_hint") : t("web.hw.edit_hint");
    const changed = setContentView(
      "vm-options:" + vm.vmid + ":" + state.lang,
      '<div class="panel">' +
        '<div class="panel-header">' +
          '<span>' + esc(t("web.tabs.options")) + " — VM " + esc(vm.vmid_formatted) + "</span>" +
          '<span class="panel-header-meta mono">' + esc(cfgLabel) + "</span>" +
        "</div>" +
        '<div class="hw-toolbar">' +
          '<span class="panel-header-meta">' + esc(hintText) + "</span>" +
        "</div>" +
        '<table class="pve-table"><tbody id="opt-tbody">' + rowsHTML + "</tbody></table>" +
      "</div>"
    );

    if (changed) {
      const tbody = document.getElementById("opt-tbody");
      if (tbody) {
        tbody.addEventListener("click", (ev) => {
          const btn = ev.target.closest("[data-opt-edit]");
          if (!btn) return;
          const key = btn.getAttribute("data-opt-edit");
          const cur = currentVM();
          if (cur && key && (!cur.running || key === "name")) {
            openHardwareEditModal(cur, key);
          }
        });
        tbody.addEventListener("dblclick", (ev) => {
          const tr = ev.target.closest("[data-opt-row]");
          if (!tr || tr.getAttribute("data-opt-editable") !== "1") return;
          const key = tr.getAttribute("data-opt-row");
          const cur = currentVM();
          if (cur && key && (!cur.running || key === "name")) {
            openHardwareEditModal(cur, key);
          }
        });
      }
    }
  }

  function formatTaskUser(tk) {
    const u = String((tk && tk.user) || "-");
    if (tk && tk.tokenid) {
      return u + "!" + tk.tokenid;
    }
    return u;
  }

  function formatTaskStatusCellHTML(tk) {
    if (tk.isRunning) {
      return '<span class="task-running"><span class="task-spinner"></span>' + esc(t("web.tasks.status_running")) + "</span>";
    }
    if (tk.ok) {
      return '<span class="task-ok">OK</span>';
    }
    return '<span class="task-err">' + esc(tk.status || "ERROR") + "</span>";
  }

  function buildTaskRowsHTML(list) {
    if (!Array.isArray(list) || list.length === 0) {
      return (
        '<tr><td colspan="8" style="color:var(--text-muted);font-style:italic;cursor:default;">' +
          esc(t("web.tasks.empty")) +
        "</td></tr>"
      );
    }
    let rows = "";
    for (let i = 0; i < list.length; i++) {
      const tk = list[i];
      const upidKey = String(tk.upid || tk.id || "");
      const isSel = Boolean(state.selectedTaskUPID && upidKey && state.selectedTaskUPID === upidKey);
      let rowCls = "";
      if (tk.isError) rowCls += " task-row-error";
      if (isSel) rowCls += " selected";
      const endHTML = tk.isRunning
        ? '<span class="task-running"><span class="task-spinner"></span></span>'
        : esc(formatTimestamp(tk.endtime));

      rows +=
        '<tr class="' + rowCls.trim() + '" data-task-upid="' + esc(upidKey) + '" tabindex="0">' +
          '<td class="mono">' + esc(formatTimestamp(tk.starttime)) + "</td>" +
          '<td class="mono">' + endHTML + "</td>" +
          '<td class="mono">' + esc(tk.node || "-") + "</td>" +
          '<td class="mono">' + esc(formatTaskUser(tk)) + "</td>" +
          "<td>" + esc(tk.description || tk.action) + "</td>" +
          '<td class="mono task-upid-cell" title="' + esc(tk.upid || "") + '">' + esc(tk.upid || "-") + "</td>" +
          '<td class="mono">' + formatTaskStatusCellHTML(tk) + "</td>" +
          '<td class="task-act-col">' +
            '<button type="button" class="task-view-btn" data-view-task="' + esc(upidKey) + '" title="' + esc(t("web.tasks.view_log")) + '" aria-label="' + esc(t("web.tasks.view_log")) + '">▸</button>' +
          "</td>" +
        "</tr>";
    }
    return rows;
  }

  function findTaskByKey(upidKey) {
    if (!upidKey) return null;
    return state.tasks.find((x) => String(x.upid || x.id || "") === String(upidKey)) || null;
  }

  function bindTaskTableEvents(tbodyEl) {
    if (!tbodyEl || tbodyEl._taskEventsBound) return;
    tbodyEl._taskEventsBound = true;

    tbodyEl.addEventListener("click", (ev) => {
      const viewBtn = ev.target.closest("[data-view-task]");
      if (viewBtn) {
        ev.stopPropagation();
        const key = viewBtn.getAttribute("data-view-task");
        const tk = findTaskByKey(key);
        if (tk) {
          state.selectedTaskUPID = key;
          renderTasks();
          if (state.activeTab === "tasks") renderContent();
          openTaskDetailModal(tk);
        }
        return;
      }
      const tr = ev.target.closest("[data-task-upid]");
      if (!tr) return;
      const key = tr.getAttribute("data-task-upid") || "";
      if (key) {
        state.selectedTaskUPID = key;
        renderTasks();
        if (state.activeTab === "tasks") renderContent();
      }
    });

    tbodyEl.addEventListener("dblclick", (ev) => {
      const tr = ev.target.closest("[data-task-upid]");
      if (!tr) return;
      const key = tr.getAttribute("data-task-upid") || "";
      const tk = findTaskByKey(key);
      if (tk) {
        state.selectedTaskUPID = key;
        openTaskDetailModal(tk);
      }
    });

    tbodyEl.addEventListener("keydown", (ev) => {
      if (ev.key !== "Enter") return;
      const tr = ev.target.closest("[data-task-upid]");
      if (!tr) return;
      const key = tr.getAttribute("data-task-upid") || "";
      const tk = findTaskByKey(key);
      if (tk) {
        ev.preventDefault();
        openTaskDetailModal(tk);
      }
    });
  }

  // Contextual Task History Tab (for either a specific VM or the whole Host Node)
  function renderTaskHistoryPanel(vm) {
    const allTasks = Array.isArray(state.tasks) ? state.tasks : [];
    const filtered = vm
      ? allTasks.filter((tk) => {
          const rawTarget = String(tk.target_id || "");
          return rawTarget === String(vm.vmid) || rawTarget === String(vm.vmid_formatted) || Number(rawTarget) === vm.vmid;
        })
      : allTasks;

    const titleText = vm
      ? (t("web.tabs.task_history") + " — VM " + vm.vmid_formatted + " (" + vm.name + ")")
      : (t("web.tabs.task_history") + " — " + activeNodeName());

    setContentView(
      "task-history:" + (vm ? vm.vmid : "host") + ":" + state.lang,
      '<div class="panel">' +
        '<div class="panel-header">' +
          "<span>" + esc(titleText) + "</span>" +
          '<span class="panel-header-meta">' + esc(t("web.tasks.dblclick_hint")) + "</span>" +
        "</div>" +
        '<table class="pve-table task-table">' +
          "<thead><tr>" +
            "<th>" + esc(t("web.tasks.col_start")) + "</th>" +
            "<th>" + esc(t("web.tasks.col_end")) + "</th>" +
            "<th>" + esc(t("web.tasks.col_node")) + "</th>" +
            "<th>" + esc(t("web.tasks.col_user")) + "</th>" +
            "<th>" + esc(t("web.tasks.col_desc")) + "</th>" +
            "<th>" + esc(t("web.tasks.col_upid")) + "</th>" +
            "<th>" + esc(t("web.tasks.col_status")) + "</th>" +
            '<th class="task-act-col"></th>' +
          "</tr></thead>" +
          '<tbody id="content-task-tbody">' + buildTaskRowsHTML(filtered) + "</tbody>" +
        "</table>" +
      "</div>"
    );

    bindTaskTableEvents(document.getElementById("content-task-tbody"));
  }

  // 4. Bottom Collapsible & Resizable Task Panel (PVE.dc.Tasks)
  function renderTasks() {
    const list = Array.isArray(state.tasks) ? state.tasks : [];
    if (els.taskCount) {
      els.taskCount.textContent = String(list.length);
    }

    const runningCount = list.filter((tk) => tk.isRunning).length;
    if (els.taskRunningBadge) {
      if (runningCount > 0) {
        els.taskRunningBadge.classList.remove("hidden");
        setHTMLIfChanged(
          els.taskRunningBadge,
          '<span class="task-spinner"></span> ' + runningCount + " " + esc(t("web.tasks.status_running"))
        );
      } else {
        els.taskRunningBadge.classList.add("hidden");
      }
    }

    if (els.taskLatest) {
      if (list.length === 0) {
        setHTMLIfChanged(els.taskLatest, "");
      } else {
        const latest = list[0];
        setHTMLIfChanged(
          els.taskLatest,
          "<span>" + esc(latest.description) + ": </span>" + formatTaskStatusCellHTML(latest)
        );
      }
    }

    if (!els.taskTbody) return;
    setHTMLIfChanged(els.taskTbody, buildTaskRowsHTML(list));
  }

  function stopTaskViewerPolling() {
    if (state.taskViewerTimer) {
      clearInterval(state.taskViewerTimer);
      state.taskViewerTimer = null;
    }
  }

  function formatDurationSec(startSec, endSec) {
    if (!startSec) return "-";
    const end = endSec ? Number(endSec) : Math.floor(Date.now() / 1000);
    const diff = Math.max(0, end - Number(startSec));
    if (diff < 60) return diff + "s";
    return formatUptime(diff);
  }

  // Proxmox.window.TaskViewer: Output | Status tabs, live 1s log tailing while running, and Stop Task button
  async function openTaskDetailModal(task) {
    if (!task) return;
    stopTaskViewerPolling();
    state.taskViewerTab = "output";

    const nodeName = task.node || activeNodeName();
    const encNode = encodeURIComponent(nodeName);
    const upid = task.upid || "";

    let liveStatus = task.isRunning ? "running" : "stopped";
    let exitStatus = task.isRunning ? "" : (task.status || "OK");
    let endTime = task.endtime || 0;
    let logText = task.output || "";

    openModal(
      t("web.tasks.detail_title", { desc: task.description || task.type || "Task" }),
      '<div class="modal-subtabs">' +
        '<div class="modal-subtabs-left">' +
          '<button type="button" class="btn btn-sm btn-primary" id="tv-tab-output">' + esc(t("web.tasks.tab_output")) + "</button>" +
          '<button type="button" class="btn btn-sm" id="tv-tab-status">' + esc(t("web.tasks.tab_status")) + "</button>" +
        "</div>" +
        '<div style="display:flex;align-items:center;gap:8px;">' +
          '<span id="tv-live-pill"></span>' +
          (upid ? '<button type="button" class="btn btn-sm btn-danger" id="tv-btn-stop" disabled>■ ' + esc(t("web.tasks.stop_task")) + "</button>" : "") +
        "</div>" +
      "</div>" +
      '<div id="tv-pane-output">' +
        '<pre class="log-pre" id="tv-log-pre" style="min-height:220px;max-height:360px;border:1px solid var(--border);">' + esc(t("web.common.loading")) + "</pre>" +
      "</div>" +
      '<div id="tv-pane-status" class="hidden">' +
        '<div class="status-list" id="tv-status-grid" style="border:1px solid var(--border);"></div>' +
      "</div>" +
      '<div class="modal-actions"><button type="button" class="btn" id="modal-cancel">' + esc(t("web.common.close")) + "</button></div>",
      true
    );

    const tabOutBtn = document.getElementById("tv-tab-output");
    const tabStBtn = document.getElementById("tv-tab-status");
    const paneOut = document.getElementById("tv-pane-output");
    const paneSt = document.getElementById("tv-pane-status");
    const logPre = document.getElementById("tv-log-pre");
    const statusGrid = document.getElementById("tv-status-grid");
    const livePill = document.getElementById("tv-live-pill");
    const stopBtn = document.getElementById("tv-btn-stop");

    const switchViewerTab = (which) => {
      state.taskViewerTab = which;
      const isOut = which === "output";
      if (paneOut) paneOut.classList.toggle("hidden", !isOut);
      if (paneSt) paneSt.classList.toggle("hidden", isOut);
      if (tabOutBtn) tabOutBtn.classList.toggle("btn-primary", isOut);
      if (tabStBtn) tabStBtn.classList.toggle("btn-primary", !isOut);
    };

    if (tabOutBtn) tabOutBtn.addEventListener("click", () => switchViewerTab("output"));
    if (tabStBtn) tabStBtn.addEventListener("click", () => switchViewerTab("status"));
    document.getElementById("modal-cancel").addEventListener("click", closeModal);

    if (stopBtn && upid) {
      stopBtn.addEventListener("click", async () => {
        stopBtn.disabled = true;
        try {
          await apiJSON("/api2/json/nodes/" + encNode + "/tasks/" + encodeURIComponent(upid), { method: "DELETE" });
        } catch (err) {
          showBanner(err.message, true);
        }
      });
    }

    const renderViewerState = () => {
      if (!document.getElementById("tv-log-pre")) {
        stopTaskViewerPolling();
        return;
      }
      const isRunningNow = liveStatus === "running";
      if (stopBtn) stopBtn.disabled = !isRunningNow;

      if (livePill) {
        if (isRunningNow) {
          setHTMLIfChanged(livePill, '<span class="task-running"><span class="task-spinner"></span>' + esc(t("web.tasks.status_running")) + "</span>");
        } else if (exitStatus === "OK") {
          setHTMLIfChanged(livePill, '<span class="pill pill-green">OK</span>');
        } else {
          setHTMLIfChanged(livePill, '<span class="pill pill-red">' + esc(exitStatus || "ERROR") + "</span>");
        }
      }

      const displayLog = logText || (isRunningNow ? t("web.common.loading") : (exitStatus || "OK"));
      if (logPre && logPre.textContent !== displayLog) {
        logPre.textContent = displayLog;
        logPre.scrollTop = logPre.scrollHeight;
      }

      if (statusGrid) {
        const statusSummary = isRunningNow ? t("web.tasks.status_running") : ("stopped: " + (exitStatus || "OK"));
        const stCls = isRunningNow ? "task-running" : (exitStatus === "OK" ? "task-ok" : "task-err");
        const upidRow = upid
          ? '<div class="status-row"><div class="status-key">' + esc(t("web.tasks.col_upid")) + '</div><div class="status-val">' +
              '<div class="inline-copy-box"><code class="mono">' + esc(upid) + '</code>' +
              '<button type="button" class="btn btn-sm" id="tv-copy-upid">' + esc(t("web.common.copy")) + "</button></div>" +
            "</div></div>"
          : "";
        const changed = setHTMLIfChanged(
          statusGrid,
          '<div class="status-row"><div class="status-key">' + esc(t("web.tasks.col_status")) + '</div><div class="status-val mono ' + stCls + '">' + esc(statusSummary) + "</div></div>" +
          '<div class="status-row"><div class="status-key">' + esc(t("web.tasks.col_desc")) + '</div><div class="status-val">' + esc(task.description || task.type || "-") + "</div></div>" +
          '<div class="status-row"><div class="status-key">' + esc(t("web.tasks.col_user")) + '</div><div class="status-val mono">' + esc(formatTaskUser(task)) + "</div></div>" +
          '<div class="status-row"><div class="status-key">' + esc(t("web.tasks.col_node")) + '</div><div class="status-val mono">' + esc(nodeName) + "</div></div>" +
          '<div class="status-row"><div class="status-key">' + esc(t("web.tasks.col_start")) + '</div><div class="status-val mono">' + esc(formatTimestamp(task.starttime)) + "</div></div>" +
          '<div class="status-row"><div class="status-key">' + esc(t("web.tasks.col_end")) + '</div><div class="status-val mono">' + esc(isRunningNow ? "-" : formatTimestamp(endTime)) + "</div></div>" +
          '<div class="status-row"><div class="status-key">' + esc(t("web.tasks.duration")) + '</div><div class="status-val mono">' + esc(formatDurationSec(task.starttime, isRunningNow ? 0 : endTime)) + "</div></div>" +
          upidRow
        );
        if (changed) {
          const copyBtn = document.getElementById("tv-copy-upid");
          if (copyBtn) copyBtn.addEventListener("click", () => copyText(upid, copyBtn));
        }
      }
    };

    const pollTaskOnce = async () => {
      if (!upid || !document.getElementById("tv-log-pre")) {
        stopTaskViewerPolling();
        return;
      }
      try {
        const [stRes, logRes] = await Promise.allSettled([
          apiJSON("/api2/json/nodes/" + encNode + "/tasks/" + encodeURIComponent(upid) + "/status"),
          apiJSON("/api2/json/nodes/" + encNode + "/tasks/" + encodeURIComponent(upid) + "/log?start=0&limit=500"),
        ]);
        if (stRes.status === "fulfilled" && stRes.value) {
          liveStatus = stRes.value.status || "stopped";
          if (stRes.value.exitstatus) exitStatus = stRes.value.exitstatus;
          if (liveStatus === "stopped" && !endTime) {
            endTime = Math.floor(Date.now() / 1000);
          }
        }
        if (logRes.status === "fulfilled" && Array.isArray(logRes.value) && logRes.value.length > 0) {
          logText = logRes.value.map((l) => l.t || "").join("\n");
        }
      } catch (_) {
        // Keep last available status/output
      }
      renderViewerState();
      if (liveStatus !== "running") {
        stopTaskViewerPolling();
        refreshAll(true);
      }
    };

    renderViewerState();
    if (upid) {
      await pollTaskOnce();
      if (liveStatus === "running" && document.getElementById("tv-log-pre")) {
        state.taskViewerTimer = setInterval(pollTaskOnce, 1000);
      }
    }
  }

  async function runVMAction(vmidStr, action, bodyObj) {
    closeStopMenu();
    state.busy = true;
    renderToolbarAndTabs();
    try {
      const node = encodeURIComponent(activeNodeName());
      let endpointAction = action;
      if (action === "stop" && bodyObj && bodyObj.force === false) {
        endpointAction = "shutdown";
      }
      const upid = await apiJSON("/api2/json/nodes/" + node + "/qemu/" + vmidStr + "/status/" + endpointAction, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(bodyObj || {}),
      });
      const logOut = await waitForUPID(upid);
      showBanner((state.lang === "en" && logOut) || t("web.banner.action_done", { action: action, vmid: vmidStr }), false);
      await refreshAll(true);
    } catch (err) {
      showBanner(t("web.err.action_failed", { action: action, vmid: vmidStr, err: err.message }), true);
      await refreshAll(true);
    } finally {
      state.busy = false;
      renderToolbarAndTabs();
    }
  }

  function openModal(title, bodyHTML, wide) {
    closeContextMenu();
    if (els.modalDialog) {
      els.modalDialog.classList.toggle("modal-wide", Boolean(wide));
    }
    els.modalTitle.textContent = title;
    els.modalBody.innerHTML = bodyHTML;
    els.modalBackdrop.classList.remove("hidden");
  }

  function closeModal() {
    stopTaskViewerPolling();
    if (els.modalDialog) {
      els.modalDialog.classList.remove("modal-wide");
    }
    els.modalBackdrop.classList.add("hidden");
    els.modalBody.innerHTML = "";
  }

  function closeStopMenu() {
    if (els.stopMenu) els.stopMenu.classList.add("hidden");
  }

  function copyText(text, btn) {
    if (navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(text).then(() => {
        const orig = btn.textContent;
        btn.textContent = t("web.common.copied");
        setTimeout(() => { btn.textContent = orig; }, 1400);
      });
    }
  }

  function spiceEndpointURL(vm) {
    const node = encodeURIComponent(activeNodeName());
    return "/api2/spiceconfig/nodes/" + node + "/qemu/" + encodeURIComponent(vm.vmid_formatted) + "/spiceproxy";
  }

  function ensureSpiceDownloadFrame() {
    let frame = document.getElementById("lab-spice-dl-frame");
    if (!frame) {
      frame = document.createElement("iframe");
      frame.id = "lab-spice-dl-frame";
      frame.name = "lab-spice-dl-frame";
      frame.style.display = "none";
      frame.setAttribute("aria-hidden", "true");
      frame.addEventListener("load", () => {
        try {
          const doc = frame.contentDocument || (frame.contentWindow && frame.contentWindow.document);
          const raw = doc && doc.body ? (doc.body.textContent || "").trim() : "";
          if (!raw) return;
          let errMsg = raw;
          try {
            const parsed = JSON.parse(raw);
            if (parsed && parsed.error) errMsg = parsed.error;
          } catch (_) {
            // Non-JSON error response
          }
          showBanner(t("web.err.spice_error", { err: errMsg }), true);
          refreshAll(true);
        } catch (_) {
          // Ignore empty frame
        }
      });
      document.body.appendChild(frame);
    }
    return frame;
  }

  function openSpiceConsole(vm) {
    if (!vm) return;
    if (!vm.running) {
      showBanner(t("web.err.vm_not_running_spice", { vmid: vm.vmid_formatted }), true);
      return;
    }
    ensureSpiceDownloadFrame();
    const link = document.createElement("a");
    link.href = spiceEndpointURL(vm);
    link.target = "lab-spice-dl-frame";
    link.rel = "noopener";
    link.style.display = "none";
    document.body.appendChild(link);
    link.click();
    link.remove();
  }

  function openStopModal(vm) {
    closeStopMenu();
    closeContextMenu();
    openModal(
      t("web.stop.title", { vmid: vm.vmid_formatted, name: vm.name }),
      '<p style="margin-top:0;">' + esc(t("web.stop.prompt", { vmid: vm.vmid_formatted })) + "</p>" +
      '<div class="modal-actions">' +
        '<button type="button" class="btn" id="modal-cancel">' + esc(t("web.common.cancel")) + "</button>" +
        '<button type="button" class="btn btn-warning" id="btn-graceful-stop">' + esc(t("web.stop.acpi")) + "</button>" +
        '<button type="button" class="btn btn-danger" id="btn-hard-stop">' + esc(t("web.stop.hard")) + "</button>" +
      "</div>"
    );
    document.getElementById("modal-cancel").addEventListener("click", closeModal);
    document.getElementById("btn-graceful-stop").addEventListener("click", () => {
      closeModal();
      runVMAction(vm.vmid_formatted, "stop", { force: false });
    });
    document.getElementById("btn-hard-stop").addEventListener("click", () => {
      closeModal();
      runVMAction(vm.vmid_formatted, "stop", { force: true });
    });
  }

  function openForceStopModal(vm) {
    if (!vm) return;
    closeStopMenu();
    closeContextMenu();
    openModal(
      t("web.stop.force_confirm_title", { vmid: vm.vmid_formatted, name: vm.name }),
      '<p style="margin-top:0;color:var(--amber);">' + esc(t("web.stop.force_confirm_prompt", { vmid: vm.vmid_formatted })) + "</p>" +
      '<div class="modal-actions">' +
        '<button type="button" class="btn" id="modal-cancel">' + esc(t("web.common.cancel")) + "</button>" +
        '<button type="button" class="btn btn-danger" id="btn-confirm-force-stop">' + esc(t("web.stop.hard")) + "</button>" +
      "</div>"
    );
    document.getElementById("modal-cancel").addEventListener("click", closeModal);
    document.getElementById("btn-confirm-force-stop").addEventListener("click", () => {
      closeModal();
      runVMAction(vm.vmid_formatted, "stop", { force: true });
    });
  }

  function openSSHModal(vm) {
    if (!vm) return;
    closeContextMenu();
    const sshHost = vm.ssh_bind && vm.ssh_bind !== "0.0.0.0" ? vm.ssh_bind : (window.location.hostname || "127.0.0.1");
    const sshUser = vm.ssh_user || (state.host && state.host.default_ssh_user) || "artisan";
    const sshCmd = "ssh -p " + vm.ssh_port + " " + sshUser + "@" + sshHost;
    openModal(
      t("web.ssh.title", { vmid: vm.vmid_formatted, name: vm.name }),
      '<p style="margin-top:0;">' + esc(t("web.ssh.desc")) + "</p>" +
      '<div class="inline-copy-box" style="margin-bottom:10px;">' +
        '<code class="mono">' + esc(sshCmd) + "</code>" +
        '<button type="button" class="btn btn-sm btn-primary" id="modal-copy-ssh">' + esc(t("web.common.copy")) + "</button>" +
      "</div>" +
      '<div class="modal-actions">' +
        '<button type="button" class="btn" id="modal-cancel">' + esc(t("web.common.close")) + "</button>" +
      "</div>"
    );
    const copyBtn = document.getElementById("modal-copy-ssh");
    if (copyBtn) copyBtn.addEventListener("click", () => copyText(sshCmd, copyBtn));
    document.getElementById("modal-cancel").addEventListener("click", closeModal);
  }

  function openHostShellModal() {
    closeContextMenu();
    const nodeName = activeNodeName();
    const hostAddr = window.location.hostname || nodeName || "127.0.0.1";
    const sshUser = (state.host && state.host.default_ssh_user) || "root";
    const sshCmd = "ssh " + sshUser + "@" + hostAddr;
    const cliCmd = "sudo lab list";
    openModal(
      t("web.ctx.host_shell") + " — " + nodeName,
      '<p style="margin-top:0;">' + esc(t("web.ctx.host_shell_desc", { node: nodeName })) + "</p>" +
      '<div class="form-group">' +
        "<label>SSH</label>" +
        '<div class="inline-copy-box"><code class="mono">' + esc(sshCmd) + '</code>' +
        '<button type="button" class="btn btn-sm" id="modal-copy-host-ssh">' + esc(t("web.common.copy")) + "</button></div>" +
      "</div>" +
      '<div class="form-group" style="margin-bottom:0;">' +
        "<label>Penguins Lab CLI</label>" +
        '<div class="inline-copy-box"><code class="mono">' + esc(cliCmd) + '</code>' +
        '<button type="button" class="btn btn-sm" id="modal-copy-host-cli">' + esc(t("web.common.copy")) + "</button></div>" +
      "</div>" +
      '<div class="modal-actions">' +
        '<button type="button" class="btn" id="modal-cancel">' + esc(t("web.common.close")) + "</button>" +
      "</div>"
    );
    const btnSsh = document.getElementById("modal-copy-host-ssh");
    if (btnSsh) btnSsh.addEventListener("click", () => copyText(sshCmd, btnSsh));
    const btnCli = document.getElementById("modal-copy-host-cli");
    if (btnCli) btnCli.addEventListener("click", () => copyText(cliCmd, btnCli));
    document.getElementById("modal-cancel").addEventListener("click", closeModal);
  }

  function openBulkActionModal(mode) {
    closeContextMenu();
    const isStart = mode === "start";
    const targets = sortedVMs().filter((v) => (isStart ? !v.running : v.running));
    if (targets.length === 0) return;

    const nodeName = activeNodeName();
    const title = isStart ? t("web.ctx.bulk_start") : t("web.ctx.bulk_shutdown");
    const promptText = isStart
      ? t("web.ctx.bulk_confirm_start", { node: nodeName, count: targets.length })
      : t("web.ctx.bulk_confirm_shutdown", { node: nodeName, count: targets.length });
    const listBadges = targets
      .map((v) => '<span class="pill pill-muted mono">VM ' + esc(v.vmid_formatted) + " (" + esc(v.name) + ")</span>")
      .join(" ");

    openModal(
      title + " — " + nodeName,
      '<p style="margin-top:0;">' + esc(promptText) + "</p>" +
      '<div style="display:flex;flex-wrap:wrap;gap:6px;margin-bottom:8px;">' + listBadges + "</div>" +
      '<div class="modal-actions">' +
        '<button type="button" class="btn" id="modal-cancel">' + esc(t("web.common.cancel")) + "</button>" +
        '<button type="button" class="btn ' + (isStart ? "btn-primary" : "btn-warning") + '" id="btn-confirm-bulk">' + esc(title) + "</button>" +
      "</div>"
    );

    document.getElementById("modal-cancel").addEventListener("click", closeModal);
    document.getElementById("btn-confirm-bulk").addEventListener("click", async () => {
      closeModal();
      state.busy = true;
      renderToolbarAndTabs();
      try {
        const encNode = encodeURIComponent(nodeName);
        const endpoint = isStart ? "start" : "shutdown";
        for (const v of targets) {
          const upid = await apiJSON("/api2/json/nodes/" + encNode + "/qemu/" + v.vmid_formatted + "/status/" + endpoint, {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: "{}",
          });
          await waitForUPID(upid);
        }
        await refreshAll(true);
      } catch (err) {
        showBanner(t("web.err.api_error", { err: err.message }), true);
        await refreshAll(true);
      } finally {
        state.busy = false;
        renderToolbarAndTabs();
      }
    });
  }

  // Proxmox VE Custom Right-Click Context Menu (PVE.qemu.CmdMenu & PVE.node.CmdMenu)
  let activeCtxTargetEl = null;

  function closeContextMenu() {
    if (activeCtxTargetEl) {
      activeCtxTargetEl.classList.remove("ctx-target");
      activeCtxTargetEl = null;
    }
    if (!els.ctxMenu || els.ctxMenu.classList.contains("hidden")) return;
    els.ctxMenu.classList.add("hidden");
    els.ctxMenu.setAttribute("aria-hidden", "true");
    if (els.ctxList) els.ctxList.innerHTML = "";
  }

  function showContextMenu(headerHTML, items, clientX, clientY, targetEl) {
    if (!els.ctxMenu || !els.ctxHeader || !els.ctxList) return;
    closeStopMenu();
    closeContextMenu();

    if (targetEl) {
      activeCtxTargetEl = targetEl;
      targetEl.classList.add("ctx-target");
    }

    els.ctxHeader.innerHTML = headerHTML;
    els.ctxList.innerHTML = "";

    for (const item of items) {
      if (item.separator) {
        const sep = document.createElement("div");
        sep.className = "pve-ctx-sep";
        sep.setAttribute("role", "separator");
        els.ctxList.appendChild(sep);
        continue;
      }
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "pve-ctx-item" + (item.danger ? " danger" : "");
      btn.setAttribute("role", "menuitem");
      btn.disabled = Boolean(item.disabled);
      btn.innerHTML =
        '<span class="pve-ctx-icon" aria-hidden="true">' + esc(item.icon || "") + "</span>" +
        '<span class="pve-ctx-label">' + esc(item.label || "") + "</span>";
      if (!item.disabled && typeof item.onClick === "function") {
        btn.addEventListener("click", (ev) => {
          ev.stopPropagation();
          closeContextMenu();
          item.onClick();
        });
      }
      els.ctxList.appendChild(btn);
    }

    els.ctxMenu.style.left = "0px";
    els.ctxMenu.style.top = "0px";
    els.ctxMenu.classList.remove("hidden");
    els.ctxMenu.setAttribute("aria-hidden", "false");

    const rect = els.ctxMenu.getBoundingClientRect();
    const pad = 6;
    const vw = window.innerWidth || document.documentElement.clientWidth || 800;
    const vh = window.innerHeight || document.documentElement.clientHeight || 600;

    let x = clientX;
    let y = clientY;
    if (x + rect.width > vw - pad) {
      x = Math.max(pad, clientX - rect.width);
      if (x + rect.width > vw - pad) {
        x = Math.max(pad, vw - rect.width - pad);
      }
    }
    if (y + rect.height > vh - pad) {
      y = Math.max(pad, clientY - rect.height);
      if (y + rect.height > vh - pad) {
        y = Math.max(pad, vh - rect.height - pad);
      }
    }
    els.ctxMenu.style.left = Math.max(pad, Math.round(x)) + "px";
    els.ctxMenu.style.top = Math.max(pad, Math.round(y)) + "px";

    const firstEnabled = els.ctxList.querySelector(".pve-ctx-item:not(:disabled)");
    if (firstEnabled) {
      firstEnabled.focus({ preventScroll: true });
    }
  }

  async function selectVMAndSwitchTab(vm, tabName) {
    if (!vm) return;
    state.userSelectedNode = true;
    state.selectedType = "vm";
    state.selectedVMID = vm.vmid;
    state.activeTab = tabName || "summary";
    if (state.activeTab === "logs") {
      await loadCurrentLogs();
    }
    renderTree();
    renderToolbarAndTabs();
    renderContent();
  }

  function openVMContextMenu(vm, clientX, clientY, targetEl) {
    if (!vm) return;
    const running = Boolean(vm.running);
    const busy = Boolean(state.busy);
    const dotCls = running ? "status-dot running" : "status-dot";
    const headerHTML =
      '<span>' + esc(t("web.ctx.vm_title", { vmid: vm.vmid_formatted, name: vm.name })) + "</span>" +
      '<span class="' + dotCls + '"></span>';

    showContextMenu(
      headerHTML,
      [
        {
          icon: "▶",
          label: t("web.toolbar.start"),
          disabled: busy || running,
          onClick: () => runVMAction(vm.vmid_formatted, "start", {}),
        },
        {
          icon: "■",
          label: t("web.toolbar.shutdown"),
          disabled: busy || !running,
          onClick: () => runVMAction(vm.vmid_formatted, "stop", { force: false }),
        },
        {
          icon: "⏹",
          label: t("web.toolbar.stop"),
          disabled: busy || !running,
          onClick: () => openStopModal(vm),
        },
        {
          icon: "⚡",
          label: t("web.toolbar.force_stop"),
          danger: true,
          disabled: busy || !running,
          onClick: () => openForceStopModal(vm),
        },
        {
          icon: "↻",
          label: t("web.toolbar.reboot"),
          disabled: busy || !running,
          onClick: () => runVMAction(vm.vmid_formatted, "reboot", {}),
        },
        { separator: true },
        {
          icon: ">_",
          label: t("web.toolbar.console"),
          disabled: busy || !running,
          onClick: () => openSpiceConsole(vm),
        },
        {
          icon: "⌘",
          label: t("web.toolbar.ssh"),
          disabled: busy,
          onClick: () => openSSHModal(vm),
        },
        { separator: true },
        {
          icon: "◎",
          label: t("web.ctx.cdrom_iso"),
          disabled: busy,
          onClick: () => openHardwareEditModal(vm, "iso"),
        },
        {
          icon: "✎",
          label: t("web.vm.edit_name_title"),
          disabled: busy,
          onClick: () => openHardwareEditModal(vm, "name"),
        },
        {
          icon: "⚙",
          label: t("web.tabs.hardware"),
          disabled: false,
          onClick: () => selectVMAndSwitchTab(vm, "hardware"),
        },
        { separator: true },
        {
          icon: "✕",
          label: t("web.toolbar.destroy"),
          danger: true,
          disabled: busy,
          onClick: () => openDeleteModal(vm),
        },
      ],
      clientX,
      clientY,
      targetEl
    );
  }

  function openNodeContextMenu(clientX, clientY, targetEl) {
    const busy = Boolean(state.busy);
    const nodeName = (state.host && state.host.hostname) || activeNodeName();
    const stoppedCount = state.vms.filter((v) => !v.running).length;
    const runningCount = state.vms.filter((v) => v.running).length;
    const headerHTML =
      '<span>' + esc(t("web.ctx.node_title", { node: nodeName })) + "</span>" +
      '<span class="status-dot host-online"></span>';

    showContextMenu(
      headerHTML,
      [
        {
          icon: "+",
          label: t("web.toolbar.create_vm"),
          disabled: busy,
          onClick: () => openCreateModal("", ""),
        },
        { separator: true },
        {
          icon: "▶",
          label: t("web.ctx.bulk_start") + (stoppedCount > 0 ? " (" + stoppedCount + ")" : ""),
          disabled: busy || stoppedCount === 0,
          onClick: () => openBulkActionModal("start"),
        },
        {
          icon: "■",
          label: t("web.ctx.bulk_shutdown") + (runningCount > 0 ? " (" + runningCount + ")" : ""),
          disabled: busy || runningCount === 0,
          onClick: () => openBulkActionModal("shutdown"),
        },
        { separator: true },
        {
          icon: ">_",
          label: t("web.ctx.host_shell"),
          disabled: false,
          onClick: () => openHostShellModal(),
        },
        {
          icon: "↻",
          label: t("web.topbar.refresh"),
          disabled: false,
          onClick: () => refreshAll(false),
        },
      ],
      clientX,
      clientY,
      targetEl
    );
  }

  function initTaskDrawerResizer() {
    if (!els.taskResizer || !els.taskDrawer) return;
    try {
      const savedH = Number(window.localStorage && window.localStorage.getItem(STORAGE_TASKS_HEIGHT_KEY));
      if (savedH >= 90 && savedH <= 480) {
        els.taskDrawer.style.height = savedH + "px";
      }
    } catch (_) {
      // Ignore storage errors
    }

    els.taskResizer.addEventListener("mousedown", (ev) => {
      if (state.tasksCollapsed) return;
      ev.preventDefault();
      const startY = ev.clientY;
      const startH = els.taskDrawer.getBoundingClientRect().height;
      els.taskResizer.classList.add("dragging");

      const onMove = (moveEv) => {
        const maxH = Math.max(140, Math.floor((window.innerHeight || 700) * 0.55));
        const nextH = Math.max(90, Math.min(maxH, Math.round(startH + (startY - moveEv.clientY))));
        els.taskDrawer.style.height = nextH + "px";
      };

      const onUp = () => {
        els.taskResizer.classList.remove("dragging");
        window.removeEventListener("mousemove", onMove);
        window.removeEventListener("mouseup", onUp);
        try {
          if (window.localStorage) {
            const finalH = Math.round(els.taskDrawer.getBoundingClientRect().height);
            window.localStorage.setItem(STORAGE_TASKS_HEIGHT_KEY, String(finalH));
          }
        } catch (_) {
          // Ignore storage errors
        }
      };

      window.addEventListener("mousemove", onMove);
      window.addEventListener("mouseup", onUp);
    });
  }

  function openDeleteModal(vm) {
    closeStopMenu();
    const runningWarn = vm.running
      ? '<p style="color:var(--amber);">' + esc(t("web.destroy.running_warn", { pid: vm.pid })) + "</p>"
      : "";
    openModal(
      t("web.destroy.title", { vmid: vm.vmid_formatted, name: vm.name }),
      '<p style="margin-top:0;">' + esc(t("web.destroy.prompt", { vmid: vm.vmid_formatted, arch: vm.arch, profile: vm.profile })) + "</p>" +
      runningWarn +
      '<div class="modal-actions">' +
        '<button type="button" class="btn" id="modal-cancel">' + esc(t("web.common.cancel")) + "</button>" +
        '<button type="button" class="btn btn-danger" id="btn-confirm-destroy">' + esc(t("web.destroy.confirm")) + "</button>" +
      "</div>"
    );
    document.getElementById("modal-cancel").addEventListener("click", closeModal);
    document.getElementById("btn-confirm-destroy").addEventListener("click", async () => {
      closeModal();
      state.busy = true;
      renderToolbarAndTabs();
      try {
        const node = encodeURIComponent(activeNodeName());
        const url = "/api2/json/nodes/" + node + "/qemu/" + vm.vmid_formatted + (vm.running ? "?force=1" : "");
        const upid = await apiJSON(url, { method: "DELETE" });
        const logOut = await waitForUPID(upid);
        showBanner((state.lang === "en" && logOut) || t("web.banner.destroyed", { vmid: vm.vmid_formatted }), false);
        delete state.vmISOSelection[vm.vmid];
        state.selectedVMID = null;
        await refreshAll(true);
      } catch (err) {
        showBanner(t("web.err.destroy_failed", { vmid: vm.vmid_formatted, err: err.message }), true);
        await refreshAll(true);
      } finally {
        state.busy = false;
        renderToolbarAndTabs();
      }
    });
  }

  function openCreateModal(prefillArch, prefillISO) {
    closeStopMenu();
    const archs = (state.host && state.host.archs) || [];
    const defaultArch = prefillArch || (state.host ? state.host.host_arch : "amd64");

    let archOpts = "";
    for (const a of archs) {
      const range = String(a.vmid_min).padStart(2, "0") + "–" + String(a.vmid_max).padStart(2, "0");
      const sel = a.name === defaultArch ? " selected" : "";
      archOpts += '<option value="' + esc(a.name) + '"' + sel + ">" +
        esc(a.name + " (" + a.accel + ", VMID " + range + ")") + "</option>";
    }

    const normPrefillISO = normalizeISOValue(prefillISO, state.isos);
    const isoOpts = buildISOOptionsHTML(state.isos, normPrefillISO, t("web.create.no_iso"));

    openModal(
      t("web.create.title"),
      '<form id="form-create-vm">' +
        '<div class="form-grid">' +
          '<div class="form-group">' +
            "<label>" + esc(t("web.create.arch")) + "</label>" +
            '<select class="form-control" name="arch" id="create-arch">' + archOpts + "</select>" +
          "</div>" +
          '<div class="form-group">' +
            "<label>" + esc(t("web.vm.field_name")) + "</label>" +
            '<input type="text" class="form-control" name="name" id="create-name" placeholder="vm-10" pattern="[A-Za-z0-9][A-Za-z0-9._-]{0,63}">' +
          "</div>" +
        "</div>" +
        '<div class="form-grid">' +
          '<div class="form-group">' +
            "<label>" + esc(t("web.create.vmid")) + "</label>" +
            '<input type="number" class="form-control" name="vmid" id="create-vmid" min="1" max="99" placeholder="' + esc(t("web.create.auto")) + '">' +
          "</div>" +
          '<div class="form-group">' +
            "<label>" + esc(t("web.create.disk")) + "</label>" +
            '<input type="text" class="form-control" name="disk_size" value="16G">' +
          "</div>" +
        "</div>" +
        '<div class="form-grid">' +
          '<div class="form-group">' +
            "<label>" + esc(t("web.create.smp")) + "</label>" +
            '<input type="number" class="form-control" name="smp" value="4" min="1" max="64">' +
          "</div>" +
          '<div class="form-group">' +
            "<label>" + esc(t("web.create.ram")) + "</label>" +
            '<input type="text" class="form-control" name="ram" value="4G">' +
          "</div>" +
        "</div>" +
        '<div class="form-group">' +
          "<label>" + esc(t("web.create.iso")) + "</label>" +
          '<select class="form-control" name="iso" id="create-iso">' + isoOpts + "</select>" +
        "</div>" +
        '<label style="display:flex;align-items:center;gap:7px;font-size:12px;margin-top:4px;cursor:pointer;">' +
          '<input type="checkbox" name="start_after_create"' + (normPrefillISO ? " checked" : "") + "> " + esc(t("web.create.start_after")) +
        "</label>" +
        '<div class="modal-actions">' +
          '<button type="button" class="btn" id="modal-cancel">' + esc(t("web.common.cancel")) + "</button>" +
          '<button type="submit" class="btn btn-primary">' + esc(t("web.create.submit")) + "</button>" +
        "</div>" +
      "</form>"
    );

    const createIsoSel = document.getElementById("create-iso");
    if (createIsoSel) createIsoSel.value = normPrefillISO;

    const archSel = document.getElementById("create-arch");
    const vmidInput = document.getElementById("create-vmid");
    const nameInput = document.getElementById("create-name");
    const updatePlaceholder = () => {
      const info = archs.find((x) => x.name === archSel.value);
      const explicitID = Number(vmidInput.value);
      if (explicitID >= 1 && explicitID <= 99) {
        if (nameInput) nameInput.placeholder = "vm-" + String(explicitID).padStart(2, "0");
      } else if (info && info.next_free_vmid) {
        const nextFmt = String(info.next_free_vmid).padStart(2, "0");
        vmidInput.placeholder = t("web.create.auto_next", { vmid: nextFmt });
        if (nameInput) nameInput.placeholder = "vm-" + nextFmt;
      } else {
        vmidInput.placeholder = t("web.create.auto");
        if (nameInput) nameInput.placeholder = "vm-10";
      }
    };
    updatePlaceholder();
    archSel.addEventListener("change", updatePlaceholder);
    vmidInput.addEventListener("input", updatePlaceholder);

    document.getElementById("modal-cancel").addEventListener("click", closeModal);
    document.getElementById("form-create-vm").addEventListener("submit", async (ev) => {
      ev.preventDefault();
      const fd = new FormData(ev.target);
      const vmName = (fd.get("name") || "").trim();
      const payload = {
        arch: fd.get("arch"),
        name: vmName,
        profile: vmName,
        vmid: fd.get("vmid") ? Number(fd.get("vmid")) : 0,
        disk_size: (fd.get("disk_size") || "16G").trim(),
        smp: Number(fd.get("smp")) || 4,
        ram: (fd.get("ram") || "4G").trim(),
        iso: normalizeISOValue(fd.get("iso") || "", state.isos),
        start_after_create: fd.get("start_after_create") === "on",
      };
      closeModal();
      state.busy = true;
      renderToolbarAndTabs();
      try {
        const node = encodeURIComponent(activeNodeName());
        const upid = await apiJSON("/api2/json/nodes/" + node + "/qemu", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(payload),
        });
        const logOut = await waitForUPID(upid);
        let createdVMID = payload.vmid || 0;
        if (!createdVMID && typeof upid === "string") {
          const parts = upid.split(":");
          if (parts.length >= 8 && parts[6]) {
            createdVMID = Number(parts[6]) || 0;
          }
        }
        if (createdVMID) {
          state.vmISOSelection[createdVMID] = { value: payload.iso, dirty: false, promise: null };
        }
        const vmidFmt = createdVMID ? String(createdVMID).padStart(2, "0") : "";
        showBanner((state.lang === "en" && logOut) || t("web.banner.created", { vmid: vmidFmt }), false);
        await refreshAll(true);
        if (createdVMID) {
          state.userSelectedNode = true;
          state.selectedType = "vm";
          state.selectedVMID = createdVMID;
          state.activeTab = "summary";
          renderTree();
          renderToolbarAndTabs();
          renderContent();
        }
      } catch (err) {
        showBanner(t("web.err.create_failed", { err: err.message }), true);
        await refreshAll(true);
      } finally {
        state.busy = false;
        renderToolbarAndTabs();
      }
    });
  }

  // Event Bindings
  if (els.langSelect) {
    els.langSelect.addEventListener("change", async () => {
      const chosen = matchSupportedLocale(els.langSelect.value) || "en";
      persistLocaleChoice(chosen);
      await loadLocale(chosen, true);
    });
  }
  if (els.loginLang) {
    els.loginLang.addEventListener("change", async () => {
      const chosen = matchSupportedLocale(els.loginLang.value) || "en";
      persistLocaleChoice(chosen);
      await loadLocale(chosen, true);
    });
  }
  if (els.formLogin) {
    els.formLogin.addEventListener("submit", async (ev) => {
      ev.preventDefault();
      const username = (els.loginUsername && els.loginUsername.value || "").trim();
      const password = (els.loginPassword && els.loginPassword.value) || "";
      const realm = (els.loginRealm && els.loginRealm.value) || "pam";
      if (!username || !password) return;
      if (els.btnLoginSubmit) els.btnLoginSubmit.disabled = true;
      try {
        const res = await apiJSON("/api2/json/access/ticket", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ username: username, realm: realm, password: password }),
        });
        saveAuthSession(res.username, res.ticket, res.CSRFPreventionToken);
        closeLoginModal();
        await refreshAll(false);
      } catch (_) {
        const al = AUTH_LABELS[state.lang] || AUTH_LABELS.en;
        openLoginModal(al.failed);
      } finally {
        if (els.btnLoginSubmit) els.btnLoginSubmit.disabled = false;
      }
    });
  }
  if (els.btnLogout) {
    els.btnLogout.addEventListener("click", () => {
      clearAuthSession();
      state.host = null;
      state.vms = [];
      state.tasks = [];
      openLoginModal("");
    });
  }

  els.btnRefresh.addEventListener("click", () => refreshAll(false));
  els.actCreate.addEventListener("click", () => {
    const vm = currentVM();
    openCreateModal(vm ? vm.arch : "", "");
  });
  els.actStart.addEventListener("click", () => {
    const vm = currentVM();
    if (vm) runVMAction(vm.vmid_formatted, "start", {});
  });
  els.actStop.addEventListener("click", () => {
    const vm = currentVM();
    if (vm) openStopModal(vm);
  });
  els.actStopCaret.addEventListener("click", (ev) => {
    ev.stopPropagation();
    if (els.stopMenu) els.stopMenu.classList.toggle("hidden");
  });
  els.menuShutdown.addEventListener("click", () => {
    const vm = currentVM();
    if (vm) runVMAction(vm.vmid_formatted, "stop", { force: false });
  });
  els.menuReboot.addEventListener("click", () => {
    const vm = currentVM();
    if (vm) runVMAction(vm.vmid_formatted, "reboot", {});
  });
  els.menuForceStop.addEventListener("click", () => {
    const vm = currentVM();
    if (vm) openForceStopModal(vm);
  });
  els.actConsole.addEventListener("click", () => {
    const vm = currentVM();
    if (vm) openSpiceConsole(vm);
  });
  els.actDelete.addEventListener("click", () => {
    const vm = currentVM();
    if (vm) openDeleteModal(vm);
  });

  document.addEventListener("mousedown", (ev) => {
    if (els.ctxMenu && !els.ctxMenu.classList.contains("hidden")) {
      if (!ev.target.closest("#pve-context-menu")) {
        closeContextMenu();
      }
    }
  });

  document.addEventListener("click", (ev) => {
    if (els.stopMenu && !els.stopMenu.classList.contains("hidden")) {
      if (!ev.target.closest("#stop-split-wrap")) {
        closeStopMenu();
      }
    }
  });

  document.addEventListener("scroll", () => {
    closeContextMenu();
  }, true);

  window.addEventListener("resize", closeContextMenu);
  window.addEventListener("blur", closeContextMenu);

  if (els.ctxMenu) {
    els.ctxMenu.addEventListener("contextmenu", (ev) => ev.preventDefault());
    els.ctxMenu.addEventListener("keydown", (ev) => {
      if (ev.key === "Escape") {
        ev.preventDefault();
        ev.stopPropagation();
        closeContextMenu();
        return;
      }
      if (ev.key !== "ArrowDown" && ev.key !== "ArrowUp" && ev.key !== "Home" && ev.key !== "End") {
        return;
      }
      const enabledItems = Array.from(els.ctxMenu.querySelectorAll(".pve-ctx-item:not(:disabled)"));
      if (enabledItems.length === 0) return;
      ev.preventDefault();
      const curIdx = enabledItems.indexOf(document.activeElement);
      let nextIdx = 0;
      if (ev.key === "Home") nextIdx = 0;
      else if (ev.key === "End") nextIdx = enabledItems.length - 1;
      else if (ev.key === "ArrowDown") nextIdx = curIdx < 0 ? 0 : (curIdx + 1) % enabledItems.length;
      else if (ev.key === "ArrowUp") nextIdx = curIdx <= 0 ? enabledItems.length - 1 : curIdx - 1;
      enabledItems[nextIdx].focus({ preventScroll: true });
    });
  }

  els.tree.addEventListener("contextmenu", (ev) => {
    const item = ev.target.closest("[data-select]");
    if (!item || !isAuthenticated()) return;
    ev.preventDefault();
    ev.stopPropagation();
    if (item.dataset.select === "vm") {
      const vmid = Number(item.dataset.vmid);
      const vm = state.vms.find((v) => v.vmid === vmid);
      if (vm) openVMContextMenu(vm, ev.clientX, ev.clientY, item);
    } else {
      openNodeContextMenu(ev.clientX, ev.clientY, item);
    }
  });

  if (els.selectedLabel) {
    els.selectedLabel.addEventListener("contextmenu", (ev) => {
      if (!isAuthenticated()) return;
      ev.preventDefault();
      const vm = currentVM();
      if (state.selectedType === "vm" && vm) {
        openVMContextMenu(vm, ev.clientX, ev.clientY, null);
      } else {
        openNodeContextMenu(ev.clientX, ev.clientY, null);
      }
    });
  }

  els.tree.addEventListener("click", async (ev) => {
    const toggleCaret = ev.target.closest("[data-toggle-tree]");
    if (toggleCaret) {
      ev.stopPropagation();
      state.treeExpanded = !state.treeExpanded;
      renderTree();
      return;
    }
    const item = ev.target.closest("[data-select]");
    if (!item) return;
    state.userSelectedNode = true;
    const sel = item.dataset.select;
    if (sel === "vm") {
      state.selectedType = "vm";
      state.selectedVMID = Number(item.dataset.vmid);
      if (state.activeTab === "logs") {
        await loadCurrentLogs();
      }
    } else {
      state.selectedType = "host";
      state.selectedVMID = null;
    }
    renderTree();
    renderToolbarAndTabs();
    renderContent();
  });

  els.tabsNav.addEventListener("click", async (ev) => {
    const btn = ev.target.closest(".tab-btn");
    if (!btn) return;
    state.activeTab = btn.dataset.tab;
    if (state.activeTab === "logs") {
      await loadCurrentLogs();
    }
    renderToolbarAndTabs();
    renderContent();
  });

  if (els.selectedLabel) {
    els.selectedLabel.addEventListener("click", (ev) => {
      const trigger = ev.target.closest("[data-edit-vm-name]");
      if (!trigger || state.busy) return;
      const vm = currentVM();
      if (vm) openHardwareEditModal(vm, "name");
    });
  }

  els.content.addEventListener("click", (ev) => {
    const editNameBtn = ev.target.closest("[data-edit-vm-name]");
    if (editNameBtn) {
      if (!state.busy) {
        const vm = currentVM();
        if (vm) openHardwareEditModal(vm, "name");
      }
      return;
    }
    const spiceLink = ev.target.closest("[data-spice-link]");
    if (spiceLink && !ev.ctrlKey && !ev.metaKey && !ev.shiftKey && !ev.button) {
      ev.preventDefault();
      const vm = currentVM();
      if (vm) openSpiceConsole(vm);
      return;
    }
    const btnArch = ev.target.closest("[data-create-arch]");
    if (btnArch) {
      openCreateModal(btnArch.getAttribute("data-create-arch") || "", "");
      return;
    }
    const btnWithISO = ev.target.closest("[data-create-with-iso]");
    if (btnWithISO) {
      openCreateModal(btnWithISO.getAttribute("data-iso-arch") || "", btnWithISO.getAttribute("data-create-with-iso") || "");
    }
  });

  if (els.taskToggle) {
    els.taskToggle.addEventListener("click", () => setTasksCollapsed(!state.tasksCollapsed));
    els.taskToggle.addEventListener("keydown", (ev) => {
      if (ev.key === "Enter" || ev.key === " ") {
        ev.preventDefault();
        setTasksCollapsed(!state.tasksCollapsed);
      }
    });
  }

  bindTaskTableEvents(els.taskTbody);
  initTaskDrawerResizer();

  els.modalClose.addEventListener("click", closeModal);
  els.modalBackdrop.addEventListener("click", (ev) => {
    if (ev.target === els.modalBackdrop) closeModal();
  });
  document.addEventListener("keydown", (ev) => {
    if (ev.key === "Escape") {
      if (els.ctxMenu && !els.ctxMenu.classList.contains("hidden")) {
        ev.preventDefault();
        closeContextMenu();
        return;
      }
      if (!els.modalBackdrop.classList.contains("hidden")) {
        closeModal();
      }
    }
  });

  document.addEventListener("visibilitychange", () => {
    if (document.visibilityState === "visible" && isAuthenticated()) {
      renewAuthTicketIfNeeded();
    }
  });

  (async function init() {
    loadTasksCollapsedPref();
    setTasksCollapsed(state.tasksCollapsed);
    loadStoredSession();
    const initialLang = detectInitialLocale();
    await loadLocale(initialLang, false);
    if (isAuthenticated()) {
      await renewAuthTicketIfNeeded();
      await refreshAll(false);
    } else {
      openLoginModal("");
    }
    setInterval(async () => {
      if (isAuthenticated()) {
        await renewAuthTicketIfNeeded();
        refreshAll(true);
      }
    }, 4000);
  })();
})();
