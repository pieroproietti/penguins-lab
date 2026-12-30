(function () {
  "use strict";

  const STORAGE_LANG_KEY = "penguins_lab_lang";
  const STORAGE_TASKS_COLLAPSED_KEY = "penguins_lab_tasks_collapsed";
  const SUPPORTED_LOCALES = ["de", "en", "es", "fr", "it", "pl", "pt", "bg", "ru", "uk", "ja", "zh", "fa"];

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
  };

  const state = {
    lang: "en",
    i18n: FALLBACK_EN,
    host: null,
    vms: [],
    isos: [],
    tasks: [],
    treeExpanded: true,
    selectedType: "host", // "host" | "vm"
    selectedVMID: null,
    userSelectedNode: false,
    activeTab: "summary", // "summary" | "hardware" | "logs"
    selectedHWKey: "name",
    logsCache: null,
    autoRefreshLogs: true,
    tasksCollapsed: false,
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
    taskToggle: document.getElementById("task-toggle"),
    taskChevron: document.getElementById("task-chevron"),
    taskTitle: document.getElementById("task-panel-title"),
    taskCount: document.getElementById("task-count"),
    taskLatest: document.getElementById("task-latest"),
    taskTbody: document.getElementById("task-tbody"),
    thTaskStart: document.getElementById("th-task-start"),
    thTaskEnd: document.getElementById("th-task-end"),
    thTaskNode: document.getElementById("th-task-node"),
    thTaskDesc: document.getElementById("th-task-desc"),
    thTaskStatus: document.getElementById("th-task-status"),
    modalBackdrop: document.getElementById("modal-backdrop"),
    modalTitle: document.getElementById("modal-title"),
    modalBody: document.getElementById("modal-body"),
    modalClose: document.getElementById("modal-close"),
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
        else if (tab === "hardware") btn.textContent = t("web.tabs.hardware");
        else if (tab === "logs") btn.textContent = t("web.tabs.logs");
      }
    }

    if (els.taskTitle) els.taskTitle.textContent = t("web.tasks.title");
    if (els.thTaskStart) els.thTaskStart.textContent = t("web.tasks.col_start");
    if (els.thTaskEnd) els.thTaskEnd.textContent = t("web.tasks.col_end");
    if (els.thTaskNode) els.thTaskNode.textContent = t("web.tasks.col_node");
    if (els.thTaskDesc) els.thTaskDesc.textContent = t("web.tasks.col_desc");
    if (els.thTaskStatus) els.thTaskStatus.textContent = t("web.tasks.col_status");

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

    try {
      const catalog = await apiJSON("/api/i18n/" + encodeURIComponent(code));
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

  async function apiJSON(url, opts) {
    let res;
    try {
      res = await fetch(url, Object.assign({ cache: "no-store" }, opts || {}));
    } catch (netErr) {
      const msg = netErr && netErr.message ? netErr.message : String(netErr);
      throw new Error("Connection failed to " + url + " (" + msg + ")");
    }
    const raw = await res.text();
    let data = {};
    if (raw && raw.trim() !== "") {
      try {
        data = JSON.parse(raw);
      } catch (parseErr) {
        if (res.ok) {
          throw new Error("Invalid JSON from " + url + ": " + parseErr.message);
        }
      }
    }
    if (!res.ok) {
      const err = new Error((data && data.error) || ("HTTP " + res.status + " on " + url));
      if (data && data.task) err.task = data.task;
      throw err;
    }
    return data;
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
    try {
      const [hostRes, vmsRes, isosRes, tasksRes] = await Promise.allSettled([
        apiJSON("/api/host"),
        apiJSON("/api/vms"),
        apiJSON("/api/isos"),
        apiJSON("/api/tasks"),
      ]);

      const errs = [];
      if (hostRes.status === "fulfilled" && hostRes.value && typeof hostRes.value === "object") {
        state.host = hostRes.value;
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
        state.tasks = tasksRes.value;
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
      state.logsCache = await apiJSON("/api/vms/" + vm.vmid_formatted + "/logs?lines=350");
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

  // 3. Main Panel Header & 3 Sub-Nav Tabs (Summary, Hardware, Logs)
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

      els.tabsNav.classList.remove("hidden");
      for (const btn of els.tabsNav.querySelectorAll(".tab-btn")) {
        btn.classList.toggle("active", btn.dataset.tab === state.activeTab);
      }
      return;
    }

    if (els.selectedIcon) els.selectedIcon.textContent = "☰";
    if (els.vmToolbarActions) els.vmToolbarActions.classList.add("hidden");
    els.actStart.disabled = true;
    els.actStop.disabled = true;
    els.actStopCaret.disabled = true;
    els.actConsole.disabled = true;
    els.actDelete.disabled = true;
    els.tabsNav.classList.add("hidden");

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
      } else if (state.activeTab === "logs") {
        renderVMLogs(vm);
      } else {
        renderVMSummary(vm);
      }
      return;
    }
    renderHostView();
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
      const res = await apiJSON("/api/vms/" + vm.vmid_formatted + "/cdrom/eject", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: "{}",
      });
      if (res && res.task) pushLocalTask(res.task);
      state.vmISOSelection[vm.vmid] = { value: "", dirty: false, promise: null };
      showBanner(t("web.banner.iso_ejected", { vmid: vm.vmid_formatted }), false);
      await refreshAll(true);
    } catch (err) {
      if (err && err.task) pushLocalTask(err.task);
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
        const res = await apiJSON("/api/vms/" + vm.vmid_formatted, {
          method: "PATCH",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(payload),
        });
        if (res && res.task) pushLocalTask(res.task);
        if (hwKey === "name") {
          const savedName = (res && res.vm && res.vm.name) || payload.name || ("vm-" + vm.vmid_formatted);
          showBanner(t("web.banner.renamed", { vmid: vm.vmid_formatted, name: savedName }), false);
        } else if (hwKey === "iso") {
          const savedISO = normalizeISOValue((res && res.vm && res.vm.iso) !== undefined ? res.vm.iso : payload.iso, state.isos);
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
        if (err && err.task) pushLocalTask(err.task);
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

  // 4. Bottom Collapsible Task Panel
  function renderTasks() {
    const list = Array.isArray(state.tasks) ? state.tasks : [];
    if (els.taskCount) {
      els.taskCount.textContent = String(list.length);
    }

    if (els.taskLatest) {
      if (list.length === 0) {
        setHTMLIfChanged(els.taskLatest, "");
      } else {
        const latest = list[0];
        const stCls = latest.ok ? "task-ok" : "task-err";
        const stTxt = latest.ok ? "OK" : latest.status;
        setHTMLIfChanged(
          els.taskLatest,
          '<span>' + esc(latest.description) + ': </span><span class="' + stCls + '">' + esc(stTxt) + "</span>"
        );
      }
    }

    if (!els.taskTbody) return;
    if (list.length === 0) {
      setHTMLIfChanged(
        els.taskTbody,
        '<tr><td colspan="5" style="color:var(--text-muted);font-style:italic;cursor:default;">' +
          esc(t("web.tasks.empty")) +
        "</td></tr>"
      );
      return;
    }

    let rows = "";
    for (let i = 0; i < list.length; i++) {
      const tk = list[i];
      const stCls = tk.ok ? "task-ok" : "task-err";
      rows +=
        '<tr data-task-idx="' + i + '">' +
          '<td class="mono">' + esc(formatTimestamp(tk.starttime)) + "</td>" +
          '<td class="mono">' + esc(formatTimestamp(tk.endtime)) + "</td>" +
          '<td class="mono">' + esc(tk.node || "-") + "</td>" +
          "<td>" + esc(tk.description || tk.action) + "</td>" +
          '<td class="mono ' + stCls + '">' + esc(tk.status || (tk.ok ? "OK" : "ERROR")) + "</td>" +
        "</tr>";
    }
    setHTMLIfChanged(els.taskTbody, rows);
  }

  function openTaskDetailModal(task) {
    if (!task) return;
    const out = task.output ? task.output : task.status;
    openModal(
      t("web.tasks.detail_title", { desc: task.description || task.action }),
      '<div class="status-list" style="border:1px solid var(--border);margin-bottom:10px;">' +
        '<div class="status-row"><div class="status-key">' + esc(t("web.tasks.col_node")) + '</div><div class="status-val mono">' + esc(task.node || "-") + "</div></div>" +
        '<div class="status-row"><div class="status-key">' + esc(t("web.tasks.col_start")) + '</div><div class="status-val mono">' + esc(formatTimestamp(task.starttime)) + "</div></div>" +
        '<div class="status-row"><div class="status-key">' + esc(t("web.tasks.col_end")) + '</div><div class="status-val mono">' + esc(formatTimestamp(task.endtime)) + "</div></div>" +
        '<div class="status-row"><div class="status-key">' + esc(t("web.tasks.col_status")) + '</div><div class="status-val mono ' + (task.ok ? "task-ok" : "task-err") + '">' + esc(task.status) + "</div></div>" +
      "</div>" +
      (out ? '<pre class="log-pre" style="min-height:110px;max-height:240px;border:1px solid var(--border);">' + esc(out) + "</pre>" : "") +
      '<div class="modal-actions"><button type="button" class="btn" id="modal-cancel">' + esc(t("web.common.close")) + "</button></div>"
    );
    document.getElementById("modal-cancel").addEventListener("click", closeModal);
  }

  async function runVMAction(vmidStr, action, bodyObj) {
    closeStopMenu();
    state.busy = true;
    renderToolbarAndTabs();
    try {
      const res = await apiJSON("/api/vms/" + vmidStr + "/" + action, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(bodyObj || {}),
      });
      if (res && res.task) pushLocalTask(res.task);
      showBanner((state.lang === "en" && res.output) || t("web.banner.action_done", { action: action, vmid: vmidStr }), false);
      await refreshAll(true);
    } catch (err) {
      if (err && err.task) pushLocalTask(err.task);
      showBanner(t("web.err.action_failed", { action: action, vmid: vmidStr, err: err.message }), true);
    } finally {
      state.busy = false;
      renderToolbarAndTabs();
    }
  }

  function openModal(title, bodyHTML) {
    els.modalTitle.textContent = title;
    els.modalBody.innerHTML = bodyHTML;
    els.modalBackdrop.classList.remove("hidden");
  }

  function closeModal() {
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
    return "/api/vms/" + encodeURIComponent(vm.vmid_formatted) + "/spice";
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
        const url = "/api/vms/" + vm.vmid_formatted + (vm.running ? "?force=1" : "");
        const res = await apiJSON(url, { method: "DELETE" });
        if (res && res.task) pushLocalTask(res.task);
        showBanner((state.lang === "en" && res.output) || t("web.banner.destroyed", { vmid: vm.vmid_formatted }), false);
        delete state.vmISOSelection[vm.vmid];
        state.selectedVMID = null;
        await refreshAll(true);
      } catch (err) {
        if (err && err.task) pushLocalTask(err.task);
        showBanner(t("web.err.destroy_failed", { vmid: vm.vmid_formatted, err: err.message }), true);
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
        const res = await apiJSON("/api/vms", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(payload),
        });
        if (res && res.task) pushLocalTask(res.task);
        if (res.vmid) {
          const savedISO = normalizeISOValue((res.vm && res.vm.iso) !== undefined ? res.vm.iso : payload.iso, state.isos);
          state.vmISOSelection[res.vmid] = { value: savedISO, dirty: false, promise: null };
        }
        const vmidFmt = String(res.vmid).padStart(2, "0");
        showBanner((state.lang === "en" && res.output) || t("web.banner.created", { vmid: vmidFmt }), false);
        await refreshAll(true);
        if (res.vmid) {
          state.userSelectedNode = true;
          state.selectedType = "vm";
          state.selectedVMID = res.vmid;
          state.activeTab = "summary";
          renderTree();
          renderToolbarAndTabs();
          renderContent();
        }
      } catch (err) {
        if (err && err.task) pushLocalTask(err.task);
        showBanner(t("web.err.create_failed", { err: err.message }), true);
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
    if (vm) runVMAction(vm.vmid_formatted, "stop", { force: true });
  });
  els.actConsole.addEventListener("click", () => {
    const vm = currentVM();
    if (vm) openSpiceConsole(vm);
  });
  els.actDelete.addEventListener("click", () => {
    const vm = currentVM();
    if (vm) openDeleteModal(vm);
  });

  document.addEventListener("click", (ev) => {
    if (els.stopMenu && !els.stopMenu.classList.contains("hidden")) {
      if (!ev.target.closest("#stop-split-wrap")) {
        closeStopMenu();
      }
    }
  });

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

  if (els.taskTbody) {
    els.taskTbody.addEventListener("click", (ev) => {
      const tr = ev.target.closest("[data-task-idx]");
      if (!tr) return;
      const idx = Number(tr.getAttribute("data-task-idx"));
      if (!Number.isNaN(idx) && state.tasks[idx]) {
        openTaskDetailModal(state.tasks[idx]);
      }
    });
  }

  els.modalClose.addEventListener("click", closeModal);
  els.modalBackdrop.addEventListener("click", (ev) => {
    if (ev.target === els.modalBackdrop) closeModal();
  });
  document.addEventListener("keydown", (ev) => {
    if (ev.key === "Escape" && !els.modalBackdrop.classList.contains("hidden")) {
      closeModal();
    }
  });

  (async function init() {
    loadTasksCollapsedPref();
    setTasksCollapsed(state.tasksCollapsed);
    const initialLang = detectInitialLocale();
    await loadLocale(initialLang, false);
    await refreshAll(false);
    setInterval(() => refreshAll(true), 4000);
  })();
})();
