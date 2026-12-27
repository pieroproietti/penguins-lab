(function () {
  "use strict";

  const STORAGE_LANG_KEY = "penguins_lab_lang";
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
    "web.tree.host_node": "Host Node",
    "web.tree.node_badge": "node",
    "web.tree.vms_group": "Virtual Machines (01–99)",
    "web.tree.no_vms": "No VMs configured",
    "web.tree.storage_group": "Storage",
    "web.toolbar.start": "Start",
    "web.toolbar.stop": "Stop",
    "web.toolbar.reboot": "Reboot",
    "web.toolbar.connect": "Connect",
    "web.toolbar.ssh": "SSH",
    "web.toolbar.destroy": "Destroy",
    "web.toolbar.create_vm": "Create VM",
    "web.toolbar.connect_running_title": "Download .vv file to open SPICE console (virt-viewer)",
    "web.toolbar.connect_stopped_title": "Start the VM to open the SPICE console",
    "web.toolbar.storage_label": "Storage local-iso — {count} ISO images",
    "web.toolbar.host_label": "Host Node '{hostname}' ({arch})",
    "web.tabs.summary": "Summary",
    "web.tabs.hardware": "Hardware",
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
    "web.storage.empty": "No .iso files found in ISO storage.",
    "web.storage.multi_unknown": "multi/unknown",
    "web.storage.create_with_iso": "+ Create VM with ISO",
    "web.storage.panel_title": "Storage local-iso",
    "web.storage.files_count": "{count} .iso files",
    "web.storage.col_iso": "ISO Image",
    "web.storage.col_arch": "Arch",
    "web.storage.col_size": "Size",
    "web.storage.col_modified": "Modified",
    "web.storage.col_actions": "Actions",
    "web.vm.runtime_ready_isolated": "ready (isolated runtime)",
    "web.vm.runtime_ready_system": "ready (system)",
    "web.vm.runtime_missing_hint": "missing (run sudo lab setup)",
    "web.vm.download_vv": "Download vm-{vmid}.vv",
    "web.vm.spice_stopped_sub": "{host}:{port} (stopped)",
    "web.vm.open_spice_vv": "▣ Open SPICE (.vv)",
    "web.vm.spice_start_hint": "start the VM to download .vv",
    "web.vm.card_status": "Status",
    "web.vm.vm_stopped_sub": "VM stopped",
    "web.vm.card_accel_cpu": "Acceleration & CPU",
    "web.vm.card_ram_disk": "RAM & Disk",
    "web.vm.allocated": "Allocated: {size}",
    "web.vm.disk_not_present": "not present",
    "web.vm.card_ssh_spice": "SSH & SPICE",
    "web.vm.summary_title": "VM {vmid} Summary ({name})",
    "web.vm.field_vmid": "VMID",
    "web.vm.field_arch_profile": "Architecture / Profile",
    "web.vm.field_qemu_bin": "QEMU Binary",
    "web.vm.field_iso": "ISO Image",
    "web.vm.iso_none_uefi": "None (UEFI disk boot)",
    "web.vm.field_started_at": "Started At",
    "web.vm.field_spice_viewer": "SPICE Viewer",
    "web.vm.field_ssh_access": "SSH Access",
    "web.vm.field_serial_log": "Serial Log",
    "web.vm.quick_boot_empty": "— Boot from qcow2 disk (no ISO) —",
    "web.vm.quick_boot_title": "Quick Boot VM {vmid}",
    "web.vm.quick_boot_start": "▶ Start VM {vmid}",
    "web.vm.iso_external": "{iso} (external)",
    "web.hw.title": "Hardware Configuration — VM {vmid}",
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
    "web.ssh.title": "SSH Connection — VM {vmid} ({name})",
    "web.ssh.desc": "Connect via SSH using the forwarded host port:",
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
    "web.err.action_failed": "Failed to {action} VM {vmid}: {err}",
    "web.err.spice_error": "SPICE console error: {err}",
    "web.err.vm_not_running_spice": "VM {vmid} is not running: start it before opening the SPICE console.",
    "web.err.destroy_failed": "Failed to destroy VM {vmid}: {err}",
    "web.err.create_failed": "Failed to create VM: {err}",
    "web.banner.iso_set": "VM {vmid}: ISO set to {iso}",
    "web.banner.iso_cleared": "VM {vmid}: ISO cleared (UEFI disk boot)",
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
    selectedType: "host", // "host" | "vm" | "storage"
    selectedVMID: null,
    activeTab: "summary", // "summary" | "hardware" | "console"
    logsCache: null,
    autoRefreshLogs: true,
    busy: false,
    initialized: false,
    apiError: null,
    vmISOSelection: {}, // { [vmid]: { value: string, dirty: boolean, promise: Promise|null } }
  };

  const els = {
    brandSubtitle: document.getElementById("brand-subtitle"),
    sidebarDatacenter: document.getElementById("sidebar-datacenter"),
    langSelect: document.getElementById("lang-select"),
    pills: document.getElementById("topbar-pills"),
    tree: document.getElementById("resource-tree"),
    selectedLabel: document.getElementById("selected-label"),
    tabsNav: document.getElementById("view-tabs"),
    banner: document.getElementById("status-banner"),
    content: document.getElementById("content-pane"),
    btnRefresh: document.getElementById("btn-refresh"),
    actStart: document.getElementById("act-start"),
    actStop: document.getElementById("act-stop"),
    actReboot: document.getElementById("act-reboot"),
    actConnect: document.getElementById("act-connect"),
    actSSH: document.getElementById("act-ssh"),
    actDestroy: document.getElementById("act-destroy"),
    actCreate: document.getElementById("act-create"),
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

  function applyStaticTranslations() {
    document.title = t("web.page_title");
    if (els.brandSubtitle) els.brandSubtitle.textContent = t("web.brand.subtitle");
    if (els.sidebarDatacenter) els.sidebarDatacenter.textContent = t("web.sidebar.datacenter");
    if (els.langSelect) {
      const langLabel = t("web.topbar.language");
      els.langSelect.title = langLabel;
      els.langSelect.setAttribute("aria-label", langLabel);
      if (els.langSelect.value !== state.lang) {
        els.langSelect.value = state.lang;
      }
    }
    if (els.btnRefresh) {
      els.btnRefresh.textContent = "↻ " + t("web.topbar.refresh");
      els.btnRefresh.title = t("web.topbar.refresh_title");
    }
    if (els.actStart) els.actStart.textContent = "▶ " + t("web.toolbar.start");
    if (els.actStop) els.actStop.textContent = "■ " + t("web.toolbar.stop");
    if (els.actReboot) els.actReboot.textContent = "↻ " + t("web.toolbar.reboot");
    if (els.actConnect) els.actConnect.textContent = "▣ " + t("web.toolbar.connect");
    if (els.actSSH) els.actSSH.textContent = ">_ " + t("web.toolbar.ssh");
    if (els.actDestroy) els.actDestroy.textContent = "✕ " + t("web.toolbar.destroy");
    if (els.actCreate) els.actCreate.textContent = "+ " + t("web.toolbar.create_vm");

    if (els.tabsNav) {
      for (const btn of els.tabsNav.querySelectorAll(".tab-btn")) {
        const tab = btn.dataset.tab;
        if (tab === "summary") btn.textContent = t("web.tabs.summary");
        else if (tab === "hardware") btn.textContent = t("web.tabs.hardware");
        else if (tab === "console") btn.textContent = t("web.tabs.console");
      }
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

  function showBanner(msg, isErr) {
    clearTimeout(showBanner._timer);
    if (!msg) {
      els.banner.classList.add("hidden");
      return;
    }
    els.banner.textContent = msg;
    els.banner.className = "status-banner " + (isErr ? "err" : "ok");
    if (!isErr) {
      showBanner._timer = setTimeout(() => els.banner.classList.add("hidden"), 7000);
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
      throw new Error((data && data.error) || ("HTTP " + res.status + " on " + url));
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
    if (!entry) {
      return serverISO;
    }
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

  function renderFatalUIError(prefix, err) {
    const msg = prefix + ": " + (err && err.message ? err.message : String(err));
    showBanner(msg, true);
    if (!state.host) {
      setHTMLIfChanged(els.pills, '<span class="pill pill-red">' + esc(t("web.err.ui_error")) + "</span>");
    }
    const changed = setContentView("error:" + state.lang,
      '<div class="panel">' +
        '<div class="panel-header"><span style="color:var(--red);">' + esc(t("web.err.web_ui_error")) + "</span></div>" +
        '<div class="panel-body">' +
          '<p style="margin-top:0;">' + esc(msg) + "</p>" +
          '<button type="button" class="btn btn-accent" id="btn-retry-error">↻ ' + esc(t("web.common.retry")) + "</button>" +
        "</div>" +
      "</div>"
    );
    if (changed) {
      const retryBtn = document.getElementById("btn-retry-error");
      if (retryBtn) {
        retryBtn.addEventListener("click", () => refreshAll(false));
      }
    }
  }

  async function refreshAll(silent) {
    try {
      const [hostRes, vmsRes, isosRes] = await Promise.allSettled([
        apiJSON("/api/host"),
        apiJSON("/api/vms"),
        apiJSON("/api/isos"),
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

      if (state.selectedType === "vm" && !currentVM()) {
        state.selectedType = state.vms.length > 0 ? "vm" : "host";
        state.selectedVMID = state.vms.length > 0 ? state.vms[0].vmid : null;
      }

      if (state.selectedType === "vm" && state.activeTab === "console" && state.autoRefreshLogs) {
        await loadCurrentLogs();
      }

      try {
        renderTopbar();
        renderTree();
        renderToolbarAndTabs();
        renderContent();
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
      state.logsCache = await apiJSON("/api/vms/" + vm.vmid_formatted + "/logs?lines=300");
    } catch (err) {
      state.logsCache = { exists: false, content: t("web.err.read_logs", { err: err.message }) };
    }
  }

  function renderTopbar() {
    if (!state.host) {
      if (state.apiError) {
        setHTMLIfChanged(els.pills, '<span class="pill pill-red">' + esc(t("web.topbar.api_conn_failed")) + "</span>");
      }
      return;
    }
    const h = state.host;
    const activeCount = state.vms.filter((v) => v.running).length;
    const kvmBadge = h.kvm_available
      ? '<span class="pill pill-green">' + esc(t("web.topbar.kvm_active", { arch: h.host_arch })) + "</span>"
      : '<span class="pill pill-amber">' + esc(t("web.topbar.tcg_fallback")) + "</span>";
    const errBadge = state.apiError
      ? '<span class="pill pill-red">' + esc(t("web.topbar.api_sync_error")) + "</span>"
      : "";

    setHTMLIfChanged(els.pills,
      '<span class="pill pill-muted">' + esc(t("web.topbar.node", { hostname: h.hostname })) + "</span>" +
      '<span class="pill pill-blue">' + esc(h.host_arch) + " • " + h.cpus + " CPU</span>" +
      kvmBadge +
      '<span class="pill pill-muted">' + esc(t("web.topbar.vms_count", { active: activeCount, total: state.vms.length })) + "</span>" +
      errBadge
    );
  }

  function renderTree() {
    const h = state.host;
    const hostTitle = h ? h.hostname + " (" + h.host_arch + ")" : "host";
    let html = '<div class="tree-group">' + esc(t("web.tree.host_node")) + "</div>";
    html +=
      '<div class="tree-item' + (state.selectedType === "host" ? " active" : "") + '" data-select="host">' +
        '<div class="tree-item-left">' +
          '<span class="status-dot host-online"></span>' +
          '<span class="tree-label"><strong>' + esc(hostTitle) + "</strong></span>" +
        "</div>" +
        '<span class="pill pill-muted">' + esc(t("web.tree.node_badge")) + "</span>" +
      "</div>";

    html += '<div class="tree-group">' + esc(t("web.tree.vms_group")) + "</div>";
    if (state.vms.length === 0) {
      html += '<div style="padding:6px 10px;color:var(--text-muted);font-size:12px;">' + esc(t("web.tree.no_vms")) + "</div>";
    } else {
      for (const v of state.vms) {
        const active = state.selectedType === "vm" && state.selectedVMID === v.vmid ? " active" : "";
        const dot = v.running ? "status-dot running" : "status-dot";
        const accCls = v.accel === "KVM" ? "pill-green" : "pill-blue";
        html +=
          '<div class="tree-item' + active + '" data-select="vm" data-vmid="' + v.vmid + '">' +
            '<div class="tree-item-left">' +
              '<span class="' + dot + '"></span>' +
              '<span class="tree-vmid">' + esc(v.vmid_formatted) + "</span>" +
              '<span class="tree-label">' + esc(v.name) + "</span>" +
            "</div>" +
            '<span class="pill ' + accCls + '">' + esc(v.accel) + "</span>" +
          "</div>";
      }
    }

    html += '<div class="tree-group">' + esc(t("web.tree.storage_group")) + "</div>";
    html +=
      '<div class="tree-item' + (state.selectedType === "storage" ? " active" : "") + '" data-select="storage">' +
        '<div class="tree-item-left">' +
          '<span style="color:var(--accent)">◉</span>' +
          '<span class="tree-label">local-iso</span>' +
        "</div>" +
        '<span class="pill pill-muted">' + state.isos.length + "</span>" +
      "</div>";

    setHTMLIfChanged(els.tree, html);
  }

  function renderToolbarAndTabs() {
    const vm = currentVM();
    if (state.selectedType === "vm" && vm) {
      const stPill = vm.running
        ? '<span class="pill pill-green">' + esc(t("web.status.running_pid", { pid: vm.pid })) + "</span>"
        : '<span class="pill pill-muted">' + esc(t("web.status.stopped")) + "</span>";
      const accPill = vm.accel === "KVM"
        ? '<span class="pill pill-green">KVM</span>'
        : '<span class="pill pill-blue">TCG</span>';
      setHTMLIfChanged(els.selectedLabel,
        "VM " + esc(vm.vmid_formatted) + " (" + esc(vm.arch + "/" + vm.profile) + ") &nbsp;" + stPill + " " + accPill
      );

      els.actStart.disabled = state.busy || vm.running;
      els.actStop.disabled = state.busy || !vm.running;
      els.actReboot.disabled = state.busy || !vm.running;
      els.actConnect.disabled = state.busy || !vm.running;
      els.actConnect.title = vm.running
        ? t("web.toolbar.connect_running_title")
        : t("web.toolbar.connect_stopped_title");
      els.actSSH.disabled = false;
      els.actDestroy.disabled = state.busy;
      els.tabsNav.classList.remove("hidden");

      for (const btn of els.tabsNav.querySelectorAll(".tab-btn")) {
        btn.classList.toggle("active", btn.dataset.tab === state.activeTab);
      }
      return;
    }

    els.actStart.disabled = true;
    els.actStop.disabled = true;
    els.actReboot.disabled = true;
    els.actConnect.disabled = true;
    els.actSSH.disabled = true;
    els.actDestroy.disabled = true;
    els.tabsNav.classList.add("hidden");

    if (state.selectedType === "storage") {
      setHTMLIfChanged(els.selectedLabel, esc(t("web.toolbar.storage_label", { count: state.isos.length })));
    } else {
      const h = state.host;
      setHTMLIfChanged(els.selectedLabel, esc(h
        ? t("web.toolbar.host_label", { hostname: h.hostname, arch: h.host_arch })
        : t("web.tree.host_node")));
    }
  }

  function renderContent() {
    if (state.selectedType === "storage") {
      renderStorageView();
      return;
    }
    if (state.selectedType === "vm") {
      const vm = currentVM();
      if (!vm) return;
      if (state.activeTab === "hardware") {
        renderVMHardware(vm);
      } else if (state.activeTab === "console") {
        renderVMConsole(vm);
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
            '<div class="panel-header"><span style="color:var(--red);">' + esc(t("web.host.backend_unreachable")) + "</span></div>" +
            '<div class="panel-body">' +
              '<p style="margin-top:0;">' + esc(state.apiError) + "</p>" +
              '<button type="button" class="btn btn-accent" id="btn-retry-host">↻ ' + esc(t("web.host.retry_connection")) + "</button>" +
            "</div>" +
          "</div>"
        );
        if (changed) {
          const retryBtn = document.getElementById("btn-retry-host");
          if (retryBtn) {
            retryBtn.addEventListener("click", () => refreshAll(false));
          }
        }
        return;
      }
      setContentView("host-loading:" + state.lang, '<div class="panel"><div class="panel-body">' + esc(t("web.common.loading")) + "</div></div>");
      return;
    }

    const archList = Array.isArray(h.archs) ? h.archs : [];
    let rows = "";
    for (const a of archList) {
      const rangeStr = String(a.vmid_min).padStart(2, "0") + "–" + String(a.vmid_max).padStart(2, "0");
      const machineCpu = (a.machine ? esc(a.machine) + " / " : "") + "-cpu " + esc(a.cpu);
      const accBadge = a.accel === "KVM"
        ? '<span class="pill pill-green">KVM (' + machineCpu + ")</span>"
        : '<span class="pill pill-blue">TCG (' + machineCpu + ")</span>";
      const rtBadge = a.runtime_ready
        ? '<span class="pill pill-green">' + esc(a.runtime_source === "local" ? t("web.runtime.isolated") : t("web.runtime.system")) + "</span>"
        : '<span class="pill pill-red">' + esc(t("web.runtime.missing")) + "</span>";

      rows +=
        '<tr title="' + esc(a.description || "") + '">' +
          '<td class="mono"><strong>' + esc(a.name) + "</strong>" + (a.native_host ? ' <span class="pill pill-amber">' + esc(t("web.host.host_badge")) + "</span>" : "") + "</td>" +
          '<td class="mono">' + rangeStr + "</td>" +
          '<td class="mono">' + esc(a.qemu_bin) + "</td>" +
          "<td>" + accBadge + "</td>" +
          "<td>" + rtBadge + "</td>" +
          "<td><button type=\"button\" class=\"btn btn-sm btn-accent\" data-create-arch=\"" + esc(a.name) + "\">+ " + esc(t("web.toolbar.create_vm")) + "</button></td>" +
        "</tr>";
    }

    const kvmSub = h.kvm_available
      ? t("web.host.kvm_rw", { device: h.kvm_device })
      : t("web.host.kvm_not_accessible", { device: h.kvm_device });

    setContentView("host:" + state.lang,
      '<div class="grid-cards">' +
        '<div class="stat-card"><div class="stat-label">' + esc(t("web.host.card_arch")) + "</div>" +
          '<div class="stat-value">' + esc(h.host_arch) + "</div>" +
          '<div class="stat-sub">GOARCH=' + esc(h.goarch) + " • " + h.cpus + " CPU</div></div>" +
        '<div class="stat-card"><div class="stat-label">' + esc(t("web.host.card_kvm")) + "</div>" +
          '<div class="stat-value">' + esc(h.kvm_available ? t("web.host.kvm_active_val") : t("web.topbar.tcg_fallback")) + "</div>" +
          '<div class="stat-sub">' + esc(kvmSub) + "</div></div>" +
        '<div class="stat-card"><div class="stat-label">' + esc(t("web.host.card_vms")) + "</div>" +
          '<div class="stat-value">' + state.vms.filter((v) => v.running).length + " / " + state.vms.length + "</div>" +
          '<div class="stat-sub">' + esc(t("web.host.card_vms_sub")) + "</div></div>" +
        '<div class="stat-card"><div class="stat-label">' + esc(t("web.host.card_workspace")) + "</div>" +
          '<div class="stat-value mono" style="font-size:13px;word-break:break-all;">' + esc(h.lab_dir) + "</div>" +
          '<div class="stat-sub">' + esc(t("web.host.default_ssh_user", { user: h.default_ssh_user })) + "</div></div>" +
      "</div>" +
      '<div class="panel">' +
        '<div class="panel-header"><span>' + esc(t("web.host.arch_panel_title")) + "</span>" +
        '<span style="color:var(--text-muted);font-weight:400;">' + esc(t("web.host.arch_panel_sub")) + "</span></div>" +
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

  function renderStorageView() {
    let rows = "";
    if (state.isos.length === 0) {
      rows = '<tr><td colspan="5" style="padding:16px;color:var(--text-muted);">' + esc(t("web.storage.empty")) + "</td></tr>";
    } else {
      for (const iso of state.isos) {
        const badge = iso.arch_hint
          ? '<span class="pill pill-blue">' + esc(iso.arch_hint) + "</span>"
          : '<span class="pill pill-muted">' + esc(t("web.storage.multi_unknown")) + "</span>";
        rows +=
          "<tr>" +
            '<td class="mono"><strong>' + esc(iso.name) + "</strong></td>" +
            "<td>" + badge + "</td>" +
            '<td class="mono">' + esc(iso.size_human) + "</td>" +
            '<td class="mono">' + esc(String(iso.mod_time || "").replace("T", " ").slice(0, 19)) + "</td>" +
            "<td><button type=\"button\" class=\"btn btn-sm btn-accent\" data-create-iso=\"" + esc(iso.rel_path) + "\" data-create-arch=\"" + esc(iso.arch_hint || "") + "\">" + esc(t("web.storage.create_with_iso")) + "</button></td>" +
          "</tr>";
      }
    }

    setContentView("storage:" + state.lang,
      '<div class="panel">' +
        '<div class="panel-header"><span>' + esc(t("web.storage.panel_title")) + '</span><span class="mono">' + esc(t("web.storage.files_count", { count: state.isos.length })) + "</span></div>" +
        '<table class="pve-table">' +
          "<thead><tr>" +
            "<th>" + esc(t("web.storage.col_iso")) + "</th>" +
            "<th>" + esc(t("web.storage.col_arch")) + "</th>" +
            "<th>" + esc(t("web.storage.col_size")) + "</th>" +
            "<th>" + esc(t("web.storage.col_modified")) + "</th>" +
            "<th>" + esc(t("web.storage.col_actions")) + "</th>" +
          "</tr></thead>" +
          "<tbody>" + rows + "</tbody>" +
        "</table>" +
      "</div>"
    );
  }

  function updateVMSummaryDataOnly(vm) {
    const statsEl = document.getElementById("vm-summary-stats");
    const titleEl = document.getElementById("vm-summary-title");
    const tbodyEl = document.getElementById("vm-summary-tbody");
    if (!statsEl || !titleEl || !tbodyEl) return;

    const rtDesc = vm.runtime_ready
      ? (vm.runtime_source === "local" ? t("web.vm.runtime_ready_isolated") : t("web.vm.runtime_ready_system"))
      : t("web.vm.runtime_missing_hint");
    const statusLabel = vm.running ? t("web.status.running") : t("web.status.stopped");
    const sshHost = vm.ssh_bind && vm.ssh_bind !== "0.0.0.0" ? vm.ssh_bind : "127.0.0.1";
    const sshUser = vm.ssh_user || (state.host && state.host.default_ssh_user) || "artisan";
    const spiceHost = vm.spice_host && vm.spice_host !== "0.0.0.0" ? vm.spice_host : "127.0.0.1";
    const spiceURL = spiceEndpointURL(vm);
    const spiceSubHTML = vm.running
      ? '<a href="' + esc(spiceURL) + '" data-spice-link="1" style="color:var(--accent);text-decoration:none;">' + esc(t("web.vm.download_vv", { vmid: vm.vmid_formatted })) + "</a>"
      : esc(t("web.vm.spice_stopped_sub", { host: spiceHost, port: vm.spice_port }));
    const spiceViewerHTML = vm.running
      ? '<a class="btn btn-sm btn-accent" href="' + esc(spiceURL) + '" data-spice-link="1">' + esc(t("web.vm.open_spice_vv")) + "</a> &nbsp;<code>lab connect " + esc(vm.vmid_formatted) + "</code> (" + esc(spiceHost) + ":" + vm.spice_port + ")"
      : '<code>lab connect ' + esc(vm.vmid_formatted) + "</code> (" + esc(spiceHost) + ":" + vm.spice_port + " — " + esc(t("web.vm.spice_start_hint")) + ")";
    const effectiveISO = getEffectiveVMISO(vm);
    const startedRow = vm.started_at
      ? '<tr><td class="kv-key">' + esc(t("web.vm.field_started_at")) + '</td><td class="mono">' + esc(String(vm.started_at).replace("T", " ")) + "</td></tr>"
      : "";
    const allocStr = vm.has_disk ? formatBytes(vm.disk_bytes) : t("web.vm.disk_not_present");

    setHTMLIfChanged(statsEl,
      '<div class="stat-card"><div class="stat-label">' + esc(t("web.vm.card_status")) + "</div>" +
        '<div class="stat-value" style="color:' + (vm.running ? "var(--green)" : "var(--text-muted)") + '">' + esc(statusLabel) + "</div>" +
        '<div class="stat-sub">' + (vm.running ? "PID " + vm.pid + (vm.qmp_status ? " • QMP: " + esc(vm.qmp_status) : "") : esc(t("web.vm.vm_stopped_sub"))) + "</div></div>" +
      '<div class="stat-card"><div class="stat-label">' + esc(t("web.vm.card_accel_cpu")) + "</div>" +
        '<div class="stat-value">' + esc(vm.accel) + " • " + vm.smp + " vCPU</div>" +
        '<div class="stat-sub">' + esc(vm.machine) + " / " + esc(vm.cpu) + "</div></div>" +
      '<div class="stat-card"><div class="stat-label">' + esc(t("web.vm.card_ram_disk")) + "</div>" +
        '<div class="stat-value">' + esc(vm.ram) + " • " + esc(vm.disk_size) + "</div>" +
        '<div class="stat-sub">' + esc(t("web.vm.allocated", { size: allocStr })) + "</div></div>" +
      '<div class="stat-card"><div class="stat-label">' + esc(t("web.vm.card_ssh_spice")) + "</div>" +
        '<div class="stat-value mono">:' + vm.ssh_port + " / :" + vm.spice_port + "</div>" +
        '<div class="stat-sub mono">' + spiceSubHTML + "</div></div>"
    );

    setHTMLIfChanged(titleEl, esc(t("web.vm.summary_title", { vmid: vm.vmid_formatted, name: vm.name })));

    setHTMLIfChanged(tbodyEl,
      '<tr><td class="kv-key">' + esc(t("web.vm.field_vmid")) + '</td><td class="mono">' + esc(vm.vmid_formatted) + "</td></tr>" +
      '<tr><td class="kv-key">' + esc(t("web.vm.field_arch_profile")) + '</td><td class="mono">' + esc(vm.arch) + " / " + esc(vm.profile) + "</td></tr>" +
      '<tr><td class="kv-key">' + esc(t("web.vm.field_qemu_bin")) + '</td><td class="mono">' + esc(vm.qemu_bin) + " — " + esc(rtDesc) + "</td></tr>" +
      '<tr><td class="kv-key">' + esc(t("web.vm.field_iso")) + '</td><td class="mono">' + esc(effectiveISO || t("web.vm.iso_none_uefi")) + "</td></tr>" +
      startedRow +
      '<tr><td class="kv-key">' + esc(t("web.vm.field_spice_viewer")) + '</td><td class="mono">' + spiceViewerHTML + "</td></tr>" +
      '<tr><td class="kv-key">' + esc(t("web.vm.field_ssh_access")) + '</td><td class="mono"><code>lab connect ssh ' + esc(vm.vmid_formatted) + "</code> (ssh -p " + vm.ssh_port + " " + esc(sshUser) + "@" + esc(sshHost) + ")</td></tr>" +
      '<tr><td class="kv-key">' + esc(t("web.vm.field_serial_log")) + '</td><td class="mono">' + esc(vm.log_file) + "</td></tr>"
    );
  }

  function persistVMISO(vm, rawISO) {
    const canonical = normalizeISOValue(rawISO, state.isos);
    const entry = {
      value: canonical,
      dirty: true,
      promise: null,
    };
    state.vmISOSelection[vm.vmid] = entry;
    vm.iso = canonical;
    if (state.selectedType === "vm" && state.selectedVMID === vm.vmid && state.activeTab === "summary") {
      updateVMSummaryDataOnly(vm);
    }

    const reqPromise = apiJSON("/api/vms/" + vm.vmid_formatted, {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ iso: canonical }),
    })
      .then((res) => {
        const savedISO = normalizeISOValue((res && res.vm && res.vm.iso) !== undefined ? res.vm.iso : canonical, state.isos);
        const cur = state.vmISOSelection[vm.vmid];
        if (cur === entry) {
          cur.value = savedISO;
          cur.dirty = false;
          cur.promise = null;
        }
        const targetVM = state.vms.find((x) => x.vmid === vm.vmid);
        if (targetVM && (!cur || cur === entry)) {
          targetVM.iso = savedISO;
          if (state.selectedType === "vm" && state.selectedVMID === vm.vmid && state.activeTab === "summary") {
            updateVMSummaryDataOnly(targetVM);
          }
        }
        if (savedISO) {
          showBanner(t("web.banner.iso_set", { vmid: vm.vmid_formatted, iso: savedISO }), false);
        } else {
          showBanner(t("web.banner.iso_cleared", { vmid: vm.vmid_formatted }), false);
        }
      })
      .catch((err) => {
        const cur = state.vmISOSelection[vm.vmid];
        if (cur === entry) {
          cur.promise = null;
        }
        showBanner(t("web.err.save_iso", { vmid: vm.vmid_formatted, err: err.message }), true);
      });

    entry.promise = reqPromise;
    return reqPromise;
  }

  async function startVMWithSelectedISO(vm) {
    if (!vm) return;
    let chosenISO = getEffectiveVMISO(vm);
    const sel = document.getElementById("quick-boot-iso");
    if (sel && els.content.dataset.viewKey === "vm-summary:" + vm.vmid + ":" + state.lang) {
      chosenISO = normalizeISOValue(sel.value, state.isos);
    }
    const pending = state.vmISOSelection[vm.vmid];
    if (pending && pending.promise) {
      await pending.promise;
    }
    await runVMAction(vm.vmid_formatted, "start", { iso: chosenISO });
  }

  function renderVMSummary(vm) {
    const viewKey = "vm-summary:" + vm.vmid + ":" + state.lang;
    if (
      els.content.dataset.viewKey !== viewKey ||
      !document.getElementById("vm-summary-stats") ||
      !document.getElementById("vm-quick-boot-wrap") ||
      !document.getElementById("vm-summary-tbody")
    ) {
      els.content.dataset.viewKey = viewKey;
      els.content._lastHTML = null;
      els.content.innerHTML =
        '<div class="grid-cards" id="vm-summary-stats"></div>' +
        '<div id="vm-quick-boot-wrap"></div>' +
        '<div class="panel">' +
          '<div class="panel-header"><span id="vm-summary-title"></span></div>' +
          '<table class="pve-table"><tbody id="vm-summary-tbody"></tbody></table>' +
        "</div>";
    }

    updateVMSummaryDataOnly(vm);

    const quickWrap = document.getElementById("vm-quick-boot-wrap");
    if (!quickWrap) return;

    if (vm.running) {
      quickWrap.classList.add("hidden");
      return;
    }
    quickWrap.classList.remove("hidden");

    const emptyLabel = t("web.vm.quick_boot_empty");
    const targetISO = getEffectiveVMISO(vm);
    const sig = computeISOsSignature(state.isos, targetISO);
    let sel = document.getElementById("quick-boot-iso");
    let btnQuick = document.getElementById("btn-quick-start");

    if (!sel || !btnQuick) {
      quickWrap.innerHTML =
        '<div class="panel">' +
          '<div class="panel-header"><span>' + esc(t("web.vm.quick_boot_title", { vmid: vm.vmid_formatted })) + "</span></div>" +
          '<div class="panel-body" style="display:flex;gap:10px;align-items:center;flex-wrap:wrap;">' +
            '<select id="quick-boot-iso" class="form-control" style="flex:1;min-width:240px;max-width:520px;">' +
              buildISOOptionsHTML(state.isos, targetISO, emptyLabel) +
            "</select>" +
            '<button type="button" class="btn btn-success" id="btn-quick-start">' + esc(t("web.vm.quick_boot_start", { vmid: vm.vmid_formatted })) + "</button>" +
          "</div>" +
        "</div>";

      sel = document.getElementById("quick-boot-iso");
      btnQuick = document.getElementById("btn-quick-start");
      sel.dataset.isosSig = sig;
      sel.value = targetISO;
      btnQuick.disabled = state.busy;

      sel.addEventListener("mousedown", () => {
        sel.dataset.interacting = "1";
      });
      sel.addEventListener("focus", () => {
        sel.dataset.interacting = "1";
      });
      sel.addEventListener("blur", () => {
        delete sel.dataset.interacting;
      });
      sel.addEventListener("change", () => {
        delete sel.dataset.interacting;
        const cur = currentVM();
        if (cur && cur.vmid === vm.vmid) {
          persistVMISO(cur, sel.value);
        }
      });

      btnQuick.addEventListener("click", () => {
        const cur = currentVM();
        if (cur) startVMWithSelectedISO(cur);
      });
      return;
    }

    btnQuick.disabled = state.busy;
    const isInteracting = document.activeElement === sel || sel.dataset.interacting === "1";
    if (isInteracting) {
      return;
    }
    if (sel.dataset.isosSig !== sig) {
      sel.innerHTML = buildISOOptionsHTML(state.isos, targetISO, emptyLabel);
      sel.dataset.isosSig = sig;
    }
    if (sel.value !== targetISO) {
      sel.value = targetISO;
    }
  }

  function renderVMHardware(vm) {
    const effectiveISO = getEffectiveVMISO(vm);
    const diskLabel = vm.disk_file || ("vms/" + vm.vmid + "/disk.qcow2");
    const cfgLabel = vm.config_file || ("qemu-server/" + vm.vmid + ".conf");
    const nvramState = vm.has_nvram ? t("web.hw.nvram_present") : t("web.hw.nvram_auto");
    setContentView("vm-hardware:" + vm.vmid + ":" + state.lang,
      '<div class="panel">' +
        '<div class="panel-header"><span>' + esc(t("web.hw.title", { vmid: vm.vmid_formatted })) + '</span><span class="mono">' + esc(cfgLabel) + " · " + esc(vm.accel) + "</span></div>" +
        '<table class="pve-table"><tbody>' +
          '<tr><td class="kv-key">' + esc(t("web.hw.memory")) + '</td><td class="mono">' + esc(vm.ram) + "</td></tr>" +
          '<tr><td class="kv-key">' + esc(t("web.hw.processors")) + '</td><td class="mono">' + vm.smp + " vCPU (cpu=" + esc(vm.cpu) + ", accel=" + esc(vm.accel) + ")</td></tr>" +
          '<tr><td class="kv-key">' + esc(t("web.hw.bios")) + '</td><td class="mono">ovmf (UEFI EDK2 + nvram.fd ' + esc(nvramState) + ")</td></tr>" +
          '<tr><td class="kv-key">' + esc(t("web.hw.machine")) + '</td><td class="mono">' + esc(vm.machine) + "</td></tr>" +
          '<tr><td class="kv-key">' + esc(t("web.hw.display")) + '</td><td class="mono">' + esc(vm.display_device) + " (" + esc(vm.display_res) + "), SPICE " + esc(vm.spice_host) + ":" + vm.spice_port + ", vdagent=on</td></tr>" +
          '<tr><td class="kv-key">' + esc(t("web.hw.hard_disk")) + '</td><td class="mono">' + esc(diskLabel) + " (size=" + esc(vm.disk_size) + ", alloc=" + esc(formatBytes(vm.disk_bytes)) + ")</td></tr>" +
          '<tr><td class="kv-key">' + esc(t("web.hw.cdrom")) + '</td><td class="mono">' + esc(effectiveISO ? (effectiveISO + ",media=cdrom") : "none,media=cdrom") + " (bus=" + esc(vm.cdrom_bus) + ")</td></tr>" +
          '<tr><td class="kv-key">' + esc(t("web.hw.network")) + '</td><td class="mono">virtio-net-pci, user/slirp hostfwd tcp:' + esc(vm.ssh_bind) + ":" + vm.ssh_port + " → :22</td></tr>" +
        "</tbody></table>" +
      "</div>"
    );
  }

  function renderVMConsole(vm) {
    const logObj = state.logsCache;
    const content = logObj && logObj.exists
      ? (logObj.content || t("web.console.empty_log"))
      : t("web.console.no_log", { vmid: vm.vmid_formatted, file: vm.log_file });

    const viewKey = "vm-console:" + vm.vmid + ":" + state.lang;
    let pre = document.getElementById("log-pre");
    if (els.content.dataset.viewKey !== viewKey || !pre) {
      els.content.dataset.viewKey = viewKey;
      els.content._lastHTML = null;
      els.content.innerHTML =
        '<div class="panel">' +
          '<div class="panel-header log-toolbar">' +
            '<span>' + esc(t("web.console.title")) + ' — <code class="mono">' + esc(vm.log_file) + "</code></span>" +
            '<div style="display:flex;gap:8px;align-items:center;">' +
              '<label style="font-size:12px;font-weight:400;color:var(--text-muted);display:flex;align-items:center;gap:4px;">' +
                '<input type="checkbox" id="chk-log-follow"' + (state.autoRefreshLogs ? " checked" : "") + "> " + esc(t("web.console.auto_refresh")) +
              "</label>" +
              '<button type="button" class="btn btn-sm" id="btn-reload-log">' + esc(t("web.console.reload_log")) + "</button>" +
              '<button type="button" class="btn btn-sm btn-accent" id="btn-console-spice">' + esc(t("web.vm.open_spice_vv")) + "</button>" +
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
        renderVMConsole(vm);
      });
      document.getElementById("btn-console-spice").addEventListener("click", () => {
        openSpiceConsole(currentVM() || vm);
      });
    }

    const btnSpice = document.getElementById("btn-console-spice");
    if (btnSpice) {
      btnSpice.disabled = state.busy || !vm.running;
      btnSpice.title = vm.running
        ? t("web.console.download_vv_title", { url: spiceEndpointURL(vm) })
        : t("web.toolbar.connect_stopped_title");
    }

    if (pre && pre.textContent !== content) {
      pre.textContent = content;
      pre.scrollTop = pre.scrollHeight;
    }
  }

  async function runVMAction(vmidStr, action, bodyObj) {
    state.busy = true;
    renderToolbarAndTabs();
    try {
      const res = await apiJSON("/api/vms/" + vmidStr + "/" + action, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(bodyObj || {}),
      });
      showBanner((state.lang === "en" && res.output) || t("web.banner.action_done", { action: action, vmid: vmidStr }), false);
      await refreshAll(true);
    } catch (err) {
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

  function openSSHModal(vm) {
    const sshHost = vm.ssh_bind && vm.ssh_bind !== "0.0.0.0" ? vm.ssh_bind : "127.0.0.1";
    const sshUser = vm.ssh_user || (state.host && state.host.default_ssh_user) || "artisan";
    const cliSSH = "lab connect ssh " + vm.vmid_formatted;
    const rawSSH = "ssh -p " + vm.ssh_port + " " + sshUser + "@" + sshHost;

    openModal(t("web.ssh.title", { vmid: vm.vmid_formatted, name: vm.name }),
      '<p style="margin-top:0;color:var(--text-muted);">' + esc(t("web.ssh.desc")) + "</p>" +
      '<div class="cmd-box"><code class="mono">' + esc(cliSSH) + '</code><button type="button" class="btn btn-sm btn-accent" data-copy="' + esc(cliSSH) + '">' + esc(t("web.common.copy")) + "</button></div>" +
      '<div class="cmd-box"><code class="mono">' + esc(rawSSH) + '</code><button type="button" class="btn btn-sm" data-copy="' + esc(rawSSH) + '">' + esc(t("web.common.copy")) + "</button></div>" +
      '<div class="modal-actions"><button type="button" class="btn" id="modal-cancel">' + esc(t("web.common.close")) + "</button></div>"
    );

    els.modalBody.querySelectorAll("[data-copy]").forEach((btn) => {
      btn.addEventListener("click", () => copyText(btn.getAttribute("data-copy"), btn));
    });
    document.getElementById("modal-cancel").addEventListener("click", closeModal);
  }

  function openStopModal(vm) {
    openModal(t("web.stop.title", { vmid: vm.vmid_formatted, name: vm.name }),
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

  function openDestroyModal(vm) {
    const runningWarn = vm.running
      ? '<p style="color:var(--amber);">' + esc(t("web.destroy.running_warn", { pid: vm.pid })) + "</p>"
      : "";
    openModal(t("web.destroy.title", { vmid: vm.vmid_formatted, name: vm.name }),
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
        showBanner((state.lang === "en" && res.output) || t("web.banner.destroyed", { vmid: vm.vmid_formatted }), false);
        delete state.vmISOSelection[vm.vmid];
        state.selectedType = "host";
        state.selectedVMID = null;
        await refreshAll(true);
      } catch (err) {
        showBanner(t("web.err.destroy_failed", { vmid: vm.vmid_formatted, err: err.message }), true);
      } finally {
        state.busy = false;
        renderToolbarAndTabs();
      }
    });
  }

  function openCreateModal(prefillArch, prefillISO) {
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

    openModal(t("web.create.title"),
      '<form id="form-create-vm">' +
        '<div class="form-grid">' +
          '<div class="form-group">' +
            "<label>" + esc(t("web.create.arch")) + "</label>" +
            '<select class="form-control" name="arch" id="create-arch">' + archOpts + "</select>" +
          "</div>" +
          '<div class="form-group">' +
            "<label>" + esc(t("web.create.profile")) + "</label>" +
            '<input type="text" class="form-control" name="profile" value="test" required pattern="[A-Za-z0-9][A-Za-z0-9._-]{0,63}">' +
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
        '<label style="display:flex;align-items:center;gap:7px;font-size:12px;margin-top:4px;">' +
          '<input type="checkbox" name="start_after_create"' + (normPrefillISO ? " checked" : "") + "> " + esc(t("web.create.start_after")) +
        "</label>" +
        '<div class="modal-actions">' +
          '<button type="button" class="btn" id="modal-cancel">' + esc(t("web.common.cancel")) + "</button>" +
          '<button type="submit" class="btn btn-accent">' + esc(t("web.create.submit")) + "</button>" +
        "</div>" +
      "</form>"
    );

    const createIsoSel = document.getElementById("create-iso");
    if (createIsoSel) {
      createIsoSel.value = normPrefillISO;
    }

    const archSel = document.getElementById("create-arch");
    const vmidInput = document.getElementById("create-vmid");
    const updatePlaceholder = () => {
      const info = archs.find((x) => x.name === archSel.value);
      if (info && info.next_free_vmid) {
        vmidInput.placeholder = t("web.create.auto_next", { vmid: String(info.next_free_vmid).padStart(2, "0") });
      } else {
        vmidInput.placeholder = t("web.create.auto");
      }
    };
    updatePlaceholder();
    archSel.addEventListener("change", updatePlaceholder);

    document.getElementById("modal-cancel").addEventListener("click", closeModal);
    document.getElementById("form-create-vm").addEventListener("submit", async (ev) => {
      ev.preventDefault();
      const fd = new FormData(ev.target);
      const payload = {
        arch: fd.get("arch"),
        profile: (fd.get("profile") || "").trim(),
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
        if (res.vmid) {
          const savedISO = normalizeISOValue((res.vm && res.vm.iso) !== undefined ? res.vm.iso : payload.iso, state.isos);
          state.vmISOSelection[res.vmid] = { value: savedISO, dirty: false, promise: null };
        }
        const vmidFmt = String(res.vmid).padStart(2, "0");
        showBanner((state.lang === "en" && res.output) || t("web.banner.created", { vmid: vmidFmt }), false);
        await refreshAll(true);
        if (res.vmid) {
          state.selectedType = "vm";
          state.selectedVMID = res.vmid;
          state.activeTab = "summary";
          renderTree();
          renderToolbarAndTabs();
          renderContent();
        }
      } catch (err) {
        showBanner(t("web.err.create_failed", { err: err.message }), true);
      } finally {
        state.busy = false;
        renderToolbarAndTabs();
      }
    });
  }

  // Event Listeners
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
    if (vm) startVMWithSelectedISO(vm);
  });
  els.actStop.addEventListener("click", () => {
    const vm = currentVM();
    if (vm) openStopModal(vm);
  });
  els.actReboot.addEventListener("click", () => {
    const vm = currentVM();
    if (vm) runVMAction(vm.vmid_formatted, "reboot", {});
  });
  els.actConnect.addEventListener("click", () => {
    const vm = currentVM();
    if (vm) openSpiceConsole(vm);
  });
  els.actSSH.addEventListener("click", () => {
    const vm = currentVM();
    if (vm) openSSHModal(vm);
  });
  els.actDestroy.addEventListener("click", () => {
    const vm = currentVM();
    if (vm) openDestroyModal(vm);
  });

  els.tree.addEventListener("click", async (ev) => {
    const item = ev.target.closest(".tree-item");
    if (!item) return;
    const sel = item.dataset.select;
    if (sel === "vm") {
      state.selectedType = "vm";
      state.selectedVMID = Number(item.dataset.vmid);
      if (state.activeTab === "console") {
        await loadCurrentLogs();
      }
    } else if (sel === "storage") {
      state.selectedType = "storage";
      state.selectedVMID = null;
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
    if (state.activeTab === "console") {
      await loadCurrentLogs();
    }
    renderToolbarAndTabs();
    renderContent();
  });

  els.content.addEventListener("click", (ev) => {
    const spiceLink = ev.target.closest("[data-spice-link]");
    if (spiceLink && !ev.ctrlKey && !ev.metaKey && !ev.shiftKey && !ev.button) {
      ev.preventDefault();
      const vm = currentVM();
      if (vm) openSpiceConsole(vm);
      return;
    }
    const btnArch = ev.target.closest("[data-create-arch]");
    if (btnArch) {
      openCreateModal(btnArch.getAttribute("data-create-arch") || "", btnArch.getAttribute("data-create-iso") || "");
    }
  });

  els.modalClose.addEventListener("click", closeModal);
  els.modalBackdrop.addEventListener("click", (ev) => {
    if (ev.target === els.modalBackdrop) closeModal();
  });

  (async function init() {
    const initialLang = detectInitialLocale();
    await loadLocale(initialLang, false);
    await refreshAll(false);
    setInterval(() => refreshAll(true), 4000);
  })();
})();
