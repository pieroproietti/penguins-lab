(function () {
  "use strict";

  const state = {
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
      throw new Error("Connessione fallita verso " + url + " (" + msg + ")");
    }
    const raw = await res.text();
    let data = {};
    if (raw && raw.trim() !== "") {
      try {
        data = JSON.parse(raw);
      } catch (parseErr) {
        if (res.ok) {
          throw new Error("JSON non valido da " + url + ": " + parseErr.message);
        }
      }
    }
    if (!res.ok) {
      throw new Error((data && data.error) || ("HTTP " + res.status + " su " + url));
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
    const parts = list.map(
      (i) => (i.rel_path || "") + ":" + (i.size_bytes || 0) + ":" + (i.size_human || "") + ":" + (i.arch_hint || "")
    );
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
      html += '<option value="' + esc(extraISO) + '">' + esc(extraISO + " (esterna)") + "</option>";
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
      setHTMLIfChanged(els.pills, '<span class="pill pill-red">Errore UI</span>');
    }
    const changed = setContentView("error",
      '<div class="panel">' +
        '<div class="panel-header"><span style="color:var(--red);">Errore interfaccia Web</span></div>' +
        '<div class="panel-body">' +
          '<p style="margin-top:0;">' + esc(msg) + "</p>" +
          '<button type="button" class="btn btn-accent" id="btn-retry-error">↻ Riprova</button>' +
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
          showBanner("Errore API: " + state.apiError, true);
        }
      } else {
        const hadApiError = Boolean(state.apiError);
        state.apiError = null;
        if (isoErr) {
          if (!silent || !state.initialized) {
            showBanner("Avviso storage ISO: " + isoErr, true);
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
        renderFatalUIError("Errore rendering UI", renderErr);
      }
    } catch (err) {
      state.apiError = err && err.message ? err.message : String(err);
      renderFatalUIError("Errore caricamento dati", err);
    }
  }

  async function loadCurrentLogs() {
    const vm = currentVM();
    if (!vm) return;
    try {
      state.logsCache = await apiJSON("/api/vms/" + vm.vmid_formatted + "/logs?lines=300");
    } catch (err) {
      state.logsCache = { exists: false, content: "Errore lettura log: " + err.message };
    }
  }

  function renderTopbar() {
    if (!state.host) {
      if (state.apiError) {
        setHTMLIfChanged(els.pills, '<span class="pill pill-red">Connessione API fallita</span>');
      }
      return;
    }
    const h = state.host;
    const activeCount = state.vms.filter((v) => v.running).length;
    const kvmBadge = h.kvm_available
      ? '<span class="pill pill-green">KVM Attivo (' + esc(h.host_arch) + ")</span>"
      : '<span class="pill pill-amber">Fallback TCG</span>';
    const errBadge = state.apiError
      ? '<span class="pill pill-red">Errore sync API</span>'
      : "";

    setHTMLIfChanged(els.pills,
      '<span class="pill pill-muted">Nodo: ' + esc(h.hostname) + "</span>" +
      '<span class="pill pill-blue">' + esc(h.host_arch) + " • " + h.cpus + " CPU</span>" +
      kvmBadge +
      '<span class="pill pill-muted">VM: ' + activeCount + "/" + state.vms.length + "</span>" +
      errBadge
    );
  }

  function renderTree() {
    const h = state.host;
    const hostTitle = h ? h.hostname + " (" + h.host_arch + ")" : "host";
    let html = '<div class="tree-group">Nodo Host</div>';
    html +=
      '<div class="tree-item' + (state.selectedType === "host" ? " active" : "") + '" data-select="host">' +
        '<div class="tree-item-left">' +
          '<span class="status-dot host-online"></span>' +
          '<span class="tree-label"><strong>' + esc(hostTitle) + "</strong></span>" +
        "</div>" +
        '<span class="pill pill-muted">node</span>' +
      "</div>";

    html += '<div class="tree-group">Virtual Machines (01–99)</div>';
    if (state.vms.length === 0) {
      html += '<div style="padding:6px 10px;color:var(--text-muted);font-size:12px;">Nessuna VM presente</div>';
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

    html += '<div class="tree-group">Storage</div>';
    html +=
      '<div class="tree-item' + (state.selectedType === "storage" ? " active" : "") + '" data-select="storage">' +
        '<div class="tree-item-left">' +
          '<span style="color:var(--accent)">◉</span>' +
          '<span class="tree-label">local-iso (./iso)</span>' +
        "</div>" +
        '<span class="pill pill-muted">' + state.isos.length + "</span>" +
      "</div>";

    setHTMLIfChanged(els.tree, html);
  }

  function renderToolbarAndTabs() {
    const vm = currentVM();
    if (state.selectedType === "vm" && vm) {
      const stPill = vm.running
        ? '<span class="pill pill-green">RUNNING (PID ' + vm.pid + ")</span>"
        : '<span class="pill pill-muted">STOPPED</span>';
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
        ? "Scarica file .vv per aprire la console SPICE (virt-viewer)"
        : "Avvia la VM per aprire la console SPICE";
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
      setHTMLIfChanged(els.selectedLabel, esc("Storage local-iso (./iso) — " + state.isos.length + " immagini ISO"));
    } else {
      const h = state.host;
      setHTMLIfChanged(els.selectedLabel, esc(h
        ? "Nodo Host '" + h.hostname + "' (" + h.host_arch + ")"
        : "Nodo Host"));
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
        const changed = setContentView("host-error",
          '<div class="panel">' +
            '<div class="panel-header"><span style="color:var(--red);">Impossibile contattare il backend Penguins Lab</span></div>' +
            '<div class="panel-body">' +
              '<p style="margin-top:0;">' + esc(state.apiError) + "</p>" +
              '<button type="button" class="btn btn-accent" id="btn-retry-host">↻ Riprova connessione</button>' +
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
      setContentView("host-loading", '<div class="panel"><div class="panel-body">Caricamento...</div></div>');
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
        ? '<span class="pill pill-green">' + esc(a.runtime_source === "local" ? "./runtime" : "sistema") + "</span>"
        : '<span class="pill pill-red">mancante</span>';

      rows +=
        '<tr title="' + esc(a.description || "") + '">' +
          '<td class="mono"><strong>' + esc(a.name) + "</strong>" + (a.native_host ? ' <span class="pill pill-amber">host</span>' : "") + "</td>" +
          '<td class="mono">' + rangeStr + "</td>" +
          '<td class="mono">' + esc(a.qemu_bin) + "</td>" +
          "<td>" + accBadge + "</td>" +
          "<td>" + rtBadge + "</td>" +
          "<td><button type=\"button\" class=\"btn btn-sm btn-accent\" data-create-arch=\"" + esc(a.name) + "\">+ Crea VM</button></td>" +
        "</tr>";
    }

    setContentView("host",
      '<div class="grid-cards">' +
        '<div class="stat-card"><div class="stat-label">Architettura Host</div>' +
          '<div class="stat-value">' + esc(h.host_arch) + "</div>" +
          '<div class="stat-sub">GOARCH=' + esc(h.goarch) + " • " + h.cpus + " CPU</div></div>" +
        '<div class="stat-card"><div class="stat-label">Accelerazione KVM</div>' +
          '<div class="stat-value">' + (h.kvm_available ? "Attiva" : "Fallback TCG") + "</div>" +
          '<div class="stat-sub">' + esc(h.kvm_device) + (h.kvm_available ? " R/W" : " non accessibile") + "</div></div>" +
        '<div class="stat-card"><div class="stat-label">VM Configurate</div>' +
          '<div class="stat-value">' + state.vms.filter((v) => v.running).length + " / " + state.vms.length + "</div>" +
          '<div class="stat-sub">Attive / Totali (range 01–99)</div></div>' +
        '<div class="stat-card"><div class="stat-label">Workspace Lab</div>' +
          '<div class="stat-value mono" style="font-size:13px;word-break:break-all;">' + esc(h.lab_dir) + "</div>" +
          '<div class="stat-sub">Utente SSH default: ' + esc(h.default_ssh_user) + "</div></div>" +
      "</div>" +
      '<div class="panel">' +
        '<div class="panel-header"><span>Architetture QEMU / UEFI EDK2</span>' +
        '<span style="color:var(--text-muted);font-weight:400;">Simmetria VMID 01–99 con Proxmox VE</span></div>' +
        '<table class="pve-table">' +
          "<thead><tr><th>Arch</th><th>Fascia VMID</th><th>Binario QEMU</th><th>Accelerazione</th><th>Runtime</th><th>Azioni</th></tr></thead>" +
          "<tbody>" + rows + "</tbody>" +
        "</table>" +
      "</div>"
    );
  }

  function renderStorageView() {
    let rows = "";
    if (state.isos.length === 0) {
      rows = '<tr><td colspan="5" style="padding:16px;color:var(--text-muted);">Nessun file .iso trovato in ./iso.</td></tr>';
    } else {
      for (const iso of state.isos) {
        const badge = iso.arch_hint
          ? '<span class="pill pill-blue">' + esc(iso.arch_hint) + "</span>"
          : '<span class="pill pill-muted">multi/unknown</span>';
        rows +=
          "<tr>" +
            '<td class="mono"><strong>' + esc(iso.name) + "</strong></td>" +
            "<td>" + badge + "</td>" +
            '<td class="mono">' + esc(iso.size_human) + "</td>" +
            '<td class="mono">' + esc(String(iso.mod_time || "").replace("T", " ").slice(0, 19)) + "</td>" +
            "<td><button type=\"button\" class=\"btn btn-sm btn-accent\" data-create-iso=\"" + esc(iso.rel_path) + "\" data-create-arch=\"" + esc(iso.arch_hint || "") + "\">+ Crea VM con ISO</button></td>" +
          "</tr>";
      }
    }

    setContentView("storage",
      '<div class="panel">' +
        '<div class="panel-header"><span>Storage ./iso</span><span class="mono">' + state.isos.length + " file .iso</span></div>" +
        '<table class="pve-table">' +
          "<thead><tr><th>Immagine ISO</th><th>Arch</th><th>Dimensione</th><th>Modifica</th><th>Azioni</th></tr></thead>" +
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
      ? "pronto (" + (vm.runtime_source === "local" ? "./runtime" : "sistema") + ")"
      : "mancante (esegui lab setup)";
    const statusLabel = String(vm.status || (vm.running ? "running" : "stopped")).toUpperCase();
    const sshHost = vm.ssh_bind && vm.ssh_bind !== "0.0.0.0" ? vm.ssh_bind : "127.0.0.1";
    const sshUser = vm.ssh_user || (state.host && state.host.default_ssh_user) || "artisan";
    const spiceHost = vm.spice_host && vm.spice_host !== "0.0.0.0" ? vm.spice_host : "127.0.0.1";
    const spiceURL = spiceEndpointURL(vm);
    const spiceSubHTML = vm.running
      ? '<a href="' + esc(spiceURL) + '" data-spice-link="1" style="color:var(--accent);text-decoration:none;">Scarica vm-' + esc(vm.vmid_formatted) + ".vv</a>"
      : esc(spiceHost) + ":" + vm.spice_port + " (ferma)";
    const spiceViewerHTML = vm.running
      ? '<a class="btn btn-sm btn-accent" href="' + esc(spiceURL) + '" data-spice-link="1">▣ Apri SPICE (.vv)</a> &nbsp;<code>lab connect ' + esc(vm.vmid_formatted) + "</code> (" + esc(spiceHost) + ":" + vm.spice_port + ")"
      : '<code>lab connect ' + esc(vm.vmid_formatted) + "</code> (" + esc(spiceHost) + ":" + vm.spice_port + " — avvia la VM per scaricare <code>.vv</code>)";
    const effectiveISO = getEffectiveVMISO(vm);
    const startedRow = vm.started_at
      ? '<tr><td class="kv-key">Avviata il</td><td class="mono">' + esc(String(vm.started_at).replace("T", " ")) + "</td></tr>"
      : "";

    setHTMLIfChanged(statsEl,
      '<div class="stat-card"><div class="stat-label">Status</div>' +
        '<div class="stat-value" style="color:' + (vm.running ? "var(--green)" : "var(--text-muted)") + '">' + esc(statusLabel) + "</div>" +
        '<div class="stat-sub">' + (vm.running ? "PID " + vm.pid + (vm.qmp_status ? " • QMP: " + esc(vm.qmp_status) : "") : "VM ferma") + "</div></div>" +
      '<div class="stat-card"><div class="stat-label">Accelerazione & CPU</div>' +
        '<div class="stat-value">' + esc(vm.accel) + " • " + vm.smp + " vCPU</div>" +
        '<div class="stat-sub">' + esc(vm.machine) + " / " + esc(vm.cpu) + "</div></div>" +
      '<div class="stat-card"><div class="stat-label">RAM & Disco</div>' +
        '<div class="stat-value">' + esc(vm.ram) + " • " + esc(vm.disk_size) + "</div>" +
        '<div class="stat-sub">Allocato: ' + esc(vm.has_disk ? formatBytes(vm.disk_bytes) : "non presente") + "</div></div>" +
      '<div class="stat-card"><div class="stat-label">SSH & SPICE</div>' +
        '<div class="stat-value mono">:' + vm.ssh_port + " / :" + vm.spice_port + "</div>" +
        '<div class="stat-sub mono">' + spiceSubHTML + "</div></div>"
    );

    setHTMLIfChanged(titleEl, esc("Riepilogo VM " + vm.vmid_formatted + " (" + vm.name + ")"));

    setHTMLIfChanged(tbodyEl,
      '<tr><td class="kv-key">VMID</td><td class="mono">' + esc(vm.vmid_formatted) + "</td></tr>" +
      '<tr><td class="kv-key">Architettura / Profilo</td><td class="mono">' + esc(vm.arch) + " / " + esc(vm.profile) + "</td></tr>" +
      '<tr><td class="kv-key">Binario QEMU</td><td class="mono">' + esc(vm.qemu_bin) + " — " + esc(rtDesc) + "</td></tr>" +
      '<tr><td class="kv-key">Immagine ISO</td><td class="mono">' + esc(effectiveISO || "Nessuna (boot da disco UEFI)") + "</td></tr>" +
      startedRow +
      '<tr><td class="kv-key">Viewer SPICE</td><td class="mono">' + spiceViewerHTML + "</td></tr>" +
      '<tr><td class="kv-key">Accesso SSH</td><td class="mono"><code>lab connect ssh ' + esc(vm.vmid_formatted) + "</code> (ssh -p " + vm.ssh_port + " " + esc(sshUser) + "@" + esc(sshHost) + ")</td></tr>" +
      '<tr><td class="kv-key">Log Seriale</td><td class="mono">' + esc(vm.log_file) + "</td></tr>"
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
        if (res && res.output) {
          showBanner(res.output, false);
        }
      })
      .catch((err) => {
        const cur = state.vmISOSelection[vm.vmid];
        if (cur === entry) {
          cur.promise = null;
        }
        showBanner("Errore salvataggio ISO su VM " + vm.vmid_formatted + ": " + err.message, true);
      });

    entry.promise = reqPromise;
    return reqPromise;
  }

  async function startVMWithSelectedISO(vm) {
    if (!vm) return;
    let chosenISO = getEffectiveVMISO(vm);
    const sel = document.getElementById("quick-boot-iso");
    if (sel && els.content.dataset.viewKey === "vm-summary:" + vm.vmid) {
      chosenISO = normalizeISOValue(sel.value, state.isos);
    }
    const pending = state.vmISOSelection[vm.vmid];
    if (pending && pending.promise) {
      await pending.promise;
    }
    await runVMAction(vm.vmid_formatted, "start", { iso: chosenISO });
  }

  function renderVMSummary(vm) {
    const viewKey = "vm-summary:" + vm.vmid;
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

    const emptyLabel = "— Boot da disco qcow2 (nessuna ISO) —";
    const targetISO = getEffectiveVMISO(vm);
    const sig = computeISOsSignature(state.isos, targetISO);
    let sel = document.getElementById("quick-boot-iso");
    let btnQuick = document.getElementById("btn-quick-start");

    if (!sel || !btnQuick) {
      quickWrap.innerHTML =
        '<div class="panel">' +
          '<div class="panel-header"><span>Avvio Rapido VM ' + esc(vm.vmid_formatted) + "</span></div>" +
          '<div class="panel-body" style="display:flex;gap:10px;align-items:center;flex-wrap:wrap;">' +
            '<select id="quick-boot-iso" class="form-control" style="flex:1;min-width:240px;max-width:520px;">' +
              buildISOOptionsHTML(state.isos, targetISO, emptyLabel) +
            "</select>" +
            '<button type="button" class="btn btn-success" id="btn-quick-start">▶ Start VM ' + esc(vm.vmid_formatted) + "</button>" +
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
    setContentView("vm-hardware:" + vm.vmid,
      '<div class="panel">' +
        '<div class="panel-header"><span>Configurazione Hardware — VM ' + esc(vm.vmid_formatted) + '</span><span class="mono">' + esc(vm.accel) + "</span></div>" +
        '<table class="pve-table"><tbody>' +
          '<tr><td class="kv-key">Memory</td><td class="mono">' + esc(vm.ram) + "</td></tr>" +
          '<tr><td class="kv-key">Processors</td><td class="mono">' + vm.smp + " vCPU (cpu=" + esc(vm.cpu) + ", accel=" + esc(vm.accel) + ")</td></tr>" +
          '<tr><td class="kv-key">BIOS / Firmware</td><td class="mono">UEFI EDK2 (pflash + vars.fd ' + (vm.has_nvram ? "presente" : "auto-generato") + ")</td></tr>" +
          '<tr><td class="kv-key">Machine</td><td class="mono">' + esc(vm.machine) + "</td></tr>" +
          '<tr><td class="kv-key">Display</td><td class="mono">' + esc(vm.display_device) + " (" + esc(vm.display_res) + "), SPICE " + esc(vm.spice_host) + ":" + vm.spice_port + ", vdagent=on</td></tr>" +
          '<tr><td class="kv-key">Hard Disk (virtio0)</td><td class="mono">vms/' + esc(vm.arch) + "/" + esc(vm.profile) + "/disk.qcow2 (size=" + esc(vm.disk_size) + ", alloc=" + esc(formatBytes(vm.disk_bytes)) + ")</td></tr>" +
          '<tr><td class="kv-key">CD/DVD Drive (cd0)</td><td class="mono">' + esc(effectiveISO || "none") + " (bus=" + esc(vm.cdrom_bus) + ")</td></tr>" +
          '<tr><td class="kv-key">Network (net0)</td><td class="mono">virtio-net-pci, user/slirp hostfwd tcp:' + esc(vm.ssh_bind) + ":" + vm.ssh_port + " → :22</td></tr>" +
        "</tbody></table>" +
      "</div>"
    );
  }

  function renderVMConsole(vm) {
    const logObj = state.logsCache;
    const content = logObj && logObj.exists
      ? (logObj.content || "[File di log vuoto — in attesa di output seriale dal guest...]")
      : "[Nessun log seriale presente per VM " + vm.vmid_formatted + " (" + vm.log_file + "). Avvia la VM per registrare la console seriale.]";

    const viewKey = "vm-console:" + vm.vmid;
    let pre = document.getElementById("log-pre");
    if (els.content.dataset.viewKey !== viewKey || !pre) {
      els.content.dataset.viewKey = viewKey;
      els.content._lastHTML = null;
      els.content.innerHTML =
        '<div class="panel">' +
          '<div class="panel-header log-toolbar">' +
            '<span>Console Seriale / Log — <code class="mono">' + esc(vm.log_file) + "</code></span>" +
            '<div style="display:flex;gap:8px;align-items:center;">' +
              '<label style="font-size:12px;font-weight:400;color:var(--text-muted);display:flex;align-items:center;gap:4px;">' +
                '<input type="checkbox" id="chk-log-follow"' + (state.autoRefreshLogs ? " checked" : "") + "> Auto-refresh" +
              "</label>" +
              '<button type="button" class="btn btn-sm" id="btn-reload-log">↻ Ricarica Log</button>' +
              '<button type="button" class="btn btn-sm btn-accent" id="btn-console-spice">▣ Apri SPICE (.vv)</button>' +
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
        ? "Scarica " + spiceEndpointURL(vm) + " (virt-viewer)"
        : "Avvia la VM per aprire la console SPICE";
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
      showBanner(res.output || ("Operazione '" + action + "' eseguita su VM " + vmidStr), false);
      await refreshAll(true);
    } catch (err) {
      showBanner("Errore " + action + " VM " + vmidStr + ": " + err.message, true);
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
        btn.textContent = "✓ Copiato";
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
            // Risposta errore non JSON
          }
          showBanner("Errore console SPICE: " + errMsg, true);
          refreshAll(true);
        } catch (_) {
          // Ignora frame vuoto
        }
      });
      document.body.appendChild(frame);
    }
    return frame;
  }

  function openSpiceConsole(vm) {
    if (!vm) return;
    if (!vm.running) {
      showBanner("La VM " + vm.vmid_formatted + " non è in esecuzione: avviala prima di aprire la console SPICE.", true);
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

  function openConnectModal(vm, mode) {
    const sshHost = vm.ssh_bind && vm.ssh_bind !== "0.0.0.0" ? vm.ssh_bind : "127.0.0.1";
    const sshUser = vm.ssh_user || (state.host && state.host.default_ssh_user) || "artisan";
    const spiceURL = spiceEndpointURL(vm);
    const cliViewer = "./lab connect " + vm.vmid_formatted;
    const cliSSH = "./lab connect ssh " + vm.vmid_formatted;
    const rawSSH = "ssh -p " + vm.ssh_port + " " + sshUser + "@" + sshHost;

    if (mode === "viewer") {
      openModal("Connect SPICE — VM " + vm.vmid_formatted + " (" + vm.name + ")",
        '<p style="margin-top:0;color:var(--text-muted);">Scarica il file <code>.vv</code> per aprire <code>remote-viewer</code> (virt-viewer) o copia il comando CLI:</p>' +
        '<div class="cmd-box"><code class="mono">' + esc(spiceURL) + '</code><a class="btn btn-sm btn-accent" href="' + esc(spiceURL) + '" id="modal-spice-dl">Scarica .vv</a></div>' +
        '<div class="cmd-box"><code class="mono">' + esc(cliViewer) + '</code><button type="button" class="btn btn-sm" data-copy="' + esc(cliViewer) + '">Copia</button></div>' +
        '<div class="modal-actions"><button type="button" class="btn" id="modal-cancel">Chiudi</button></div>'
      );
      const dlBtn = document.getElementById("modal-spice-dl");
      if (dlBtn) {
        dlBtn.addEventListener("click", (ev) => {
          ev.preventDefault();
          closeModal();
          openSpiceConsole(vm);
        });
      }
    } else {
      openModal("Connessione SSH — VM " + vm.vmid_formatted + " (" + vm.name + ")",
        '<p style="margin-top:0;color:var(--text-muted);">Connettiti via SSH alla porta inoltrata sull\'host:</p>' +
        '<div class="cmd-box"><code class="mono">' + esc(cliSSH) + '</code><button type="button" class="btn btn-sm btn-accent" data-copy="' + esc(cliSSH) + '">Copia</button></div>' +
        '<div class="cmd-box"><code class="mono">' + esc(rawSSH) + '</code><button type="button" class="btn btn-sm" data-copy="' + esc(rawSSH) + '">Copia</button></div>' +
        '<div class="modal-actions"><button type="button" class="btn" id="modal-cancel">Chiudi</button></div>'
      );
    }

    els.modalBody.querySelectorAll("[data-copy]").forEach((btn) => {
      btn.addEventListener("click", () => copyText(btn.getAttribute("data-copy"), btn));
    });
    document.getElementById("modal-cancel").addEventListener("click", closeModal);
  }

  function openStopModal(vm) {
    openModal("Stop VM " + vm.vmid_formatted + " (" + vm.name + ")",
      '<p style="margin-top:0;">Scegli la modalità di arresto per la VM <strong>' + esc(vm.vmid_formatted) + "</strong>:</p>" +
      '<div class="modal-actions">' +
        '<button type="button" class="btn" id="modal-cancel">Annulla</button>' +
        '<button type="button" class="btn btn-warning" id="btn-graceful-stop">■ Shutdown ACPI (QMP)</button>' +
        '<button type="button" class="btn btn-danger" id="btn-hard-stop">⚡ Hard Stop (--force)</button>' +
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
      ? '<p style="color:var(--amber);">La VM è attualmente in esecuzione (PID ' + vm.pid + '). Confermando verrà fermata forzatamente ed eliminata.</p>'
      : "";
    openModal("Destroy VM " + vm.vmid_formatted + " (" + vm.name + ")",
      '<p style="margin-top:0;">Eliminare definitivamente disco qcow2, NVRAM e configurazione di <strong>VM ' +
      esc(vm.vmid_formatted) + " (" + esc(vm.arch + "/" + vm.profile) + ")</strong>?</p>" +
      runningWarn +
      '<div class="modal-actions">' +
        '<button type="button" class="btn" id="modal-cancel">Annulla</button>' +
        '<button type="button" class="btn btn-danger" id="btn-confirm-destroy">✕ Elimina definitivamente</button>' +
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
        showBanner(res.output || ("VM " + vm.vmid_formatted + " eliminata."), false);
        delete state.vmISOSelection[vm.vmid];
        state.selectedType = "host";
        state.selectedVMID = null;
        await refreshAll(true);
      } catch (err) {
        showBanner("Errore destroy VM " + vm.vmid_formatted + ": " + err.message, true);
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
    const isoOpts = buildISOOptionsHTML(state.isos, normPrefillISO, "— Nessuna ISO —");

    openModal("+ Crea Nuova VM",
      '<form id="form-create-vm">' +
        '<div class="form-grid">' +
          '<div class="form-group">' +
            "<label>Architettura</label>" +
            '<select class="form-control" name="arch" id="create-arch">' + archOpts + "</select>" +
          "</div>" +
          '<div class="form-group">' +
            "<label>Profilo (es. test, furnace, eggs)</label>" +
            '<input type="text" class="form-control" name="profile" value="test" required pattern="[A-Za-z0-9][A-Za-z0-9._-]{0,63}">' +
          "</div>" +
        "</div>" +
        '<div class="form-grid">' +
          '<div class="form-group">' +
            "<label>VMID (01–99, vuoto = auto)</label>" +
            '<input type="number" class="form-control" name="vmid" id="create-vmid" min="1" max="99" placeholder="Auto">' +
          "</div>" +
          '<div class="form-group">' +
            "<label>Disco qcow2</label>" +
            '<input type="text" class="form-control" name="disk_size" value="32G">' +
          "</div>" +
        "</div>" +
        '<div class="form-grid">' +
          '<div class="form-group">' +
            "<label>vCPU (SMP)</label>" +
            '<input type="number" class="form-control" name="smp" value="4" min="1" max="64">' +
          "</div>" +
          '<div class="form-group">' +
            "<label>Memoria RAM</label>" +
            '<input type="text" class="form-control" name="ram" value="4G">' +
          "</div>" +
        "</div>" +
        '<div class="form-group">' +
          "<label>Immagine ISO (opzionale)</label>" +
          '<select class="form-control" name="iso" id="create-iso">' + isoOpts + "</select>" +
        "</div>" +
        '<label style="display:flex;align-items:center;gap:7px;font-size:12px;margin-top:4px;">' +
          '<input type="checkbox" name="start_after_create"' + (normPrefillISO ? " checked" : "") + "> Avvia subito la VM dopo la creazione" +
        "</label>" +
        '<div class="modal-actions">' +
          '<button type="button" class="btn" id="modal-cancel">Annulla</button>' +
          '<button type="submit" class="btn btn-accent">Crea VM</button>' +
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
        vmidInput.placeholder = "Auto (" + String(info.next_free_vmid).padStart(2, "0") + ")";
      } else {
        vmidInput.placeholder = "Auto";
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
        disk_size: (fd.get("disk_size") || "32G").trim(),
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
        showBanner(res.output || ("Creata VM " + String(res.vmid).padStart(2, "0")), false);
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
        showBanner("Errore creazione VM: " + err.message, true);
      } finally {
        state.busy = false;
        renderToolbarAndTabs();
      }
    });
  }

  // Event Listeners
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
    if (vm) openConnectModal(vm, "ssh");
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
    if (spiceLink && !ev.ctrlKey && !ev.metaKey && !ev.shiftKey && ev.button === 0) {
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

  refreshAll(false);
  setInterval(() => refreshAll(true), 4000);
})();
