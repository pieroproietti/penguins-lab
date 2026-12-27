(function () {
  "use strict";

  const state = {
    host: null,
    vms: [],
    isos: [],
    selectedType: "host", // "host" | "vm" | "storage"
    selectedVMID: null,
    hostTab: "summary", // "summary" | "shell"
    activeTab: "summary", // "summary" | "hardware" | "console"
    consoleMode: "terminal", // "terminal" | "serial"
    logsCache: null,
    autoFollowLogs: true,
    busy: false,
  };

  const els = {
    pills: document.getElementById("topbar-pills"),
    tree: document.getElementById("resource-tree"),
    selectedLabel: document.getElementById("selected-label"),
    tabsNav: document.getElementById("view-tabs"),
    banner: document.getElementById("status-banner"),
    content: document.getElementById("content-pane"),
    btnRefresh: document.getElementById("btn-refresh"),
    btnOpenCreate: document.getElementById("btn-open-create"),
    actHostShell: document.getElementById("act-host-shell"),
    actHostSep: document.getElementById("act-host-sep"),
    actStart: document.getElementById("act-start"),
    actReboot: document.getElementById("act-reboot"),
    actStop: document.getElementById("act-stop"),
    actForceStop: document.getElementById("act-force-stop"),
    actConsole: document.getElementById("act-console"),
    actSSH: document.getElementById("act-ssh"),
    modalBackdrop: document.getElementById("modal-backdrop"),
    modalTitle: document.getElementById("modal-title"),
    modalBody: document.getElementById("modal-body"),
    modalClose: document.getElementById("modal-close"),
  };

  const textEncoder = new TextEncoder();
  let termSession = null;

  function esc(str) {
    if (str === null || str === undefined) return "";
    return String(str)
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
    let val = b;
    while (val >= 1024 && idx < units.length - 1) {
      val /= 1024;
      idx++;
    }
    return (idx === 0 ? val : val.toFixed(1)) + " " + units[idx];
  }

  function showBanner(msg, isErr) {
    if (!msg) {
      els.banner.classList.add("hidden");
      return;
    }
    els.banner.textContent = msg;
    els.banner.className = "status-banner " + (isErr ? "err" : "ok");
    clearTimeout(showBanner._t);
    showBanner._t = setTimeout(() => {
      els.banner.classList.add("hidden");
    }, 8000);
    scheduleTerminalFit();
  }

  async function apiJSON(url, opts) {
    const res = await fetch(url, opts);
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      throw new Error(data.error || ("HTTP " + res.status));
    }
    return data;
  }

  function currentVM() {
    if (state.selectedType !== "vm") return null;
    return state.vms.find((v) => v.vmid === state.selectedVMID) || null;
  }

  function isTerminalViewActive() {
    if (state.selectedType === "host" && state.hostTab === "shell") return true;
    if (state.selectedType === "vm" && state.activeTab === "console" && state.consoleMode === "terminal") return true;
    return false;
  }

  function desiredTerminalKey() {
    if (state.selectedType === "host" && state.hostTab === "shell") {
      return "host";
    }
    if (state.selectedType === "vm" && state.activeTab === "console" && state.consoleMode === "terminal") {
      const vm = currentVM();
      return vm ? "vm:" + vm.vmid : null;
    }
    return null;
  }

  function buildWSURL(apiPath, cols, rows) {
    const proto = window.location.protocol === "https:" ? "wss:" : "ws:";
    const sep = apiPath.indexOf("?") === -1 ? "?" : "&";
    return proto + "//" + window.location.host + apiPath + sep + "cols=" + (cols || 80) + "&rows=" + (rows || 24);
  }

  function sendTerminalResize(ws, cols, rows) {
    if (!ws || ws.readyState !== WebSocket.OPEN) return;
    if (!cols || !rows || cols < 2 || rows < 1) return;
    ws.send(JSON.stringify({ type: "resize", cols: cols, rows: rows }));
  }

  function scheduleTerminalFit() {
    if (!termSession || !termSession.fitAddon) return;
    if (termSession._fitRAF) cancelAnimationFrame(termSession._fitRAF);
    termSession._fitRAF = requestAnimationFrame(() => {
      if (!termSession || !termSession.fitAddon) return;
      try {
        termSession.fitAddon.fit();
        if (termSession.term) {
          sendTerminalResize(termSession.ws, termSession.term.cols, termSession.term.rows);
        }
      } catch (_) {}
    });
  }

  function destroyTerminalSession() {
    if (!termSession) return;
    const prev = termSession;
    termSession = null;

    if (prev._fitRAF) {
      cancelAnimationFrame(prev._fitRAF);
    }
    if (prev.resizeObserver) {
      try { prev.resizeObserver.disconnect(); } catch (_) {}
    }
    if (prev.onWindowResize) {
      window.removeEventListener("resize", prev.onWindowResize);
    }
    if (prev.ws) {
      prev.ws.onopen = null;
      prev.ws.onmessage = null;
      prev.ws.onerror = null;
      prev.ws.onclose = null;
      try {
        if (prev.ws.readyState === WebSocket.OPEN || prev.ws.readyState === WebSocket.CONNECTING) {
          prev.ws.close(1000, "client disconnect");
        }
      } catch (_) {}
    }
    if (prev.term) {
      try { prev.term.dispose(); } catch (_) {}
    }
  }

  function disconnectCurrentTerminal() {
    if (!termSession || !termSession.ws) return;
    const ws = termSession.ws;
    if (ws.readyState === WebSocket.OPEN || ws.readyState === WebSocket.CONNECTING) {
      try { ws.close(1000, "user disconnect"); } catch (_) {}
    }
  }

  function updateTerminalStatusDOM() {
    const pill = document.getElementById("term-conn-pill");
    const btnDisc = document.getElementById("btn-term-disconnect");
    if (!pill || !termSession) return;

    if (termSession.status === "connected") {
      pill.className = "pill pill-green";
      pill.textContent = "● Connesso" + (termSession.endpointLabel ? " — " + termSession.endpointLabel : "");
      if (btnDisc) btnDisc.disabled = false;
    } else if (termSession.status === "connecting") {
      pill.className = "pill pill-amber";
      pill.textContent = "◌ Connessione...";
      if (btnDisc) btnDisc.disabled = false;
    } else {
      pill.className = "pill pill-muted";
      pill.textContent = "○ Disconnesso";
      if (btnDisc) btnDisc.disabled = true;
    }
  }

  function connectTerminalSession(key, wsPath, endpointLabel) {
    destroyTerminalSession();

    const mountEl = document.getElementById("xterm-mount");
    if (!mountEl) return;
    mountEl.innerHTML = "";

    const session = {
      key: key,
      wsPath: wsPath,
      endpointLabel: endpointLabel || "",
      status: "connecting",
      ws: null,
      term: null,
      fitAddon: null,
      resizeObserver: null,
      onWindowResize: null,
      _fitRAF: 0,
    };
    termSession = session;
    updateTerminalStatusDOM();

    if (typeof window.Terminal === "function") {
      const term = new window.Terminal({
        cursorBlink: true,
        fontSize: 13,
        fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, "Liberation Mono", monospace',
        scrollback: 5000,
        convertEol: false,
        theme: {
          background: "#0b0f14",
          foreground: "#e4eaf0",
          cursor: "#e57000",
          selectionBackground: "rgba(229, 112, 0, 0.32)",
          black: "#14191f",
          red: "#e74c3c",
          green: "#2ecc71",
          yellow: "#f39c12",
          blue: "#4aa3df",
          magenta: "#b07cc6",
          cyan: "#38c6bd",
          white: "#d5dee7",
          brightBlack: "#61707f",
          brightRed: "#ff6b5b",
          brightGreen: "#54e38e",
          brightYellow: "#ffb84d",
          brightBlue: "#6ec1f8",
          brightMagenta: "#ca9ce0",
          brightCyan: "#5ce0d8",
          brightWhite: "#ffffff",
        },
      });

      const fitAddon = window.FitAddon && typeof window.FitAddon.FitAddon === "function"
        ? new window.FitAddon.FitAddon()
        : null;
      if (fitAddon) {
        term.loadAddon(fitAddon);
      }

      term.open(mountEl);
      session.term = term;
      session.fitAddon = fitAddon;

      if (fitAddon) {
        try { fitAddon.fit(); } catch (_) {}
      }

      const wsURL = buildWSURL(wsPath, term.cols, term.rows);
      const ws = new WebSocket(wsURL);
      ws.binaryType = "arraybuffer";
      session.ws = ws;

      term.onData((data) => {
        if (session !== termSession) return;
        if (session.status === "disconnected" && (data === "\r" || data === "\n")) {
          connectTerminalSession(key, wsPath, endpointLabel);
          return;
        }
        if (ws.readyState === WebSocket.OPEN) {
          ws.send(textEncoder.encode(data));
        }
      });

      if (typeof term.onBinary === "function") {
        term.onBinary((data) => {
          if (session !== termSession || ws.readyState !== WebSocket.OPEN) return;
          const buf = new Uint8Array(data.length);
          for (let i = 0; i < data.length; i++) {
            buf[i] = data.charCodeAt(i) & 0xff;
          }
          ws.send(buf);
        });
      }

      term.onResize((size) => {
        if (session !== termSession) return;
        sendTerminalResize(ws, size.cols, size.rows);
      });

      ws.onopen = () => {
        if (session !== termSession) return;
        session.status = "connected";
        updateTerminalStatusDOM();
        scheduleTerminalFit();
        term.focus();
      };

      ws.onmessage = (ev) => {
        if (session !== termSession) return;
        if (ev.data instanceof ArrayBuffer) {
          term.write(new Uint8Array(ev.data));
        } else if (typeof ev.data === "string") {
          term.write(ev.data);
        }
      };

      ws.onclose = () => {
        if (session !== termSession) return;
        session.status = "disconnected";
        updateTerminalStatusDOM();
        term.write('\r\n\x1b[90m[Sessione chiusa — premi Invio o clicca "Riconnetti" per riaprire]\x1b[0m\r\n');
      };

      ws.onerror = () => {
        if (session !== termSession) return;
      };

      if (typeof window.ResizeObserver === "function") {
        const ro = new window.ResizeObserver(() => {
          if (session === termSession) scheduleTerminalFit();
        });
        ro.observe(mountEl);
        session.resizeObserver = ro;
      }
      session.onWindowResize = () => {
        if (session === termSession) scheduleTerminalFit();
      };
      window.addEventListener("resize", session.onWindowResize);
      term.focus();
      return;
    }

    // Fallback leggero senza dipendenze se xterm.min.js non fosse disponibile
    mountEl.innerHTML =
      '<div class="fallback-term">' +
        '<pre class="fallback-term-out" id="fb-term-out"></pre>' +
        '<input type="text" class="fallback-term-in" id="fb-term-in" placeholder="Digita un comando e premi Invio...">' +
      "</div>";
    const outPre = document.getElementById("fb-term-out");
    const inBox = document.getElementById("fb-term-in");
    const decoder = new TextDecoder("utf-8");
    const ws = new WebSocket(buildWSURL(wsPath, 80, 24));
    ws.binaryType = "arraybuffer";
    session.ws = ws;

    ws.onopen = () => {
      if (session !== termSession) return;
      session.status = "connected";
      updateTerminalStatusDOM();
      sendTerminalResize(ws, 80, 24);
      if (inBox) inBox.focus();
    };
    ws.onmessage = (ev) => {
      if (session !== termSession || !outPre) return;
      const chunk = ev.data instanceof ArrayBuffer
        ? decoder.decode(new Uint8Array(ev.data), { stream: true })
        : String(ev.data);
      outPre.textContent += chunk;
      outPre.scrollTop = outPre.scrollHeight;
    };
    ws.onclose = () => {
      if (session !== termSession) return;
      session.status = "disconnected";
      updateTerminalStatusDOM();
      if (outPre) outPre.textContent += "\n[Sessione chiusa]\n";
    };
    if (inBox) {
      inBox.addEventListener("keydown", (e) => {
        if (e.key === "Enter" && ws.readyState === WebSocket.OPEN) {
          ws.send(textEncoder.encode(inBox.value + "\n"));
          inBox.value = "";
        }
      });
    }
  }

  async function refreshAll(silent) {
    try {
      const [host, vms, isos] = await Promise.all([
        apiJSON("/api/host"),
        apiJSON("/api/vms"),
        apiJSON("/api/isos"),
      ]);
      state.host = host;
      state.vms = Array.isArray(vms) ? vms : [];
      state.isos = Array.isArray(isos) ? isos : [];

      if (state.selectedType === "vm" && !currentVM()) {
        state.selectedType = state.vms.length > 0 ? "vm" : "host";
        state.selectedVMID = state.vms.length > 0 ? state.vms[0].vmid : null;
      }

      if (state.selectedType === "vm" && state.activeTab === "console" && state.consoleMode === "serial") {
        await fetchCurrentVMLogs();
      }

      renderTopbar();
      renderTree();
      renderToolbarAndTabs();
      renderContent();
    } catch (err) {
      if (!silent) showBanner("Errore caricamento stato API: " + err.message, true);
    }
  }

  async function fetchCurrentVMLogs() {
    const vm = currentVM();
    if (!vm) return;
    try {
      state.logsCache = await apiJSON("/api/vms/" + vm.vmid_formatted + "/logs?lines=250");
    } catch (err) {
      state.logsCache = { arch: vm.arch, exists: false, content: "Errore lettura log: " + err.message };
    }
  }

  function renderTopbar() {
    if (!state.host) return;
    const h = state.host;
    const runningCount = state.vms.filter((v) => v.running).length;
    const kvmPill = h.kvm_available
      ? '<span class="pill pill-green">KVM Ready (' + esc(h.host_arch) + ')</span>'
      : '<span class="pill pill-amber">TCG Fallback (no /dev/kvm)</span>';

    els.pills.innerHTML =
      '<span class="pill pill-muted">Nodo: ' + esc(h.hostname) + "</span>" +
      '<span class="pill pill-blue">Host: ' + esc(h.host_arch) + " (" + h.cpus + " CPU)</span>" +
      kvmPill +
      '<span class="pill pill-muted">VM attive: ' + runningCount + "/" + state.vms.length + "</span>";
  }

  function renderTree() {
    const h = state.host;
    const hostName = h ? h.hostname + " (" + h.host_arch + ")" : "host";
    let html = '<div class="tree-group-label">Datacenter</div>';

    const hostActive = state.selectedType === "host" ? " active" : "";
    html +=
      '<div class="tree-item' + hostActive + '" data-select="host">' +
        '<div class="tree-item-left">' +
          '<span class="status-dot host-online"></span>' +
          '<span class="tree-label"><strong>' + esc(hostName) + "</strong></span>" +
        "</div>" +
        '<span class="pill pill-muted">node</span>' +
      "</div>";

    html += '<div class="tree-group-label">Virtual Machines (01–99)</div>';
    if (state.vms.length === 0) {
      html += '<div style="padding:4px 10px;color:var(--text-muted);font-size:12px;">Nessuna VM inizializzata</div>';
    } else {
      for (const v of state.vms) {
        const isSel = state.selectedType === "vm" && state.selectedVMID === v.vmid;
        const dotCls = v.running ? "status-dot running" : "status-dot";
        const accelCls = v.accel === "kvm" ? "pill-green" : "pill-blue";
        html +=
          '<div class="tree-item' + (isSel ? " active" : "") + '" data-select="vm" data-vmid="' + v.vmid + '">' +
            '<div class="tree-item-left">' +
              '<span class="' + dotCls + '"></span>' +
              '<span class="tree-vmid">' + esc(v.vmid_formatted) + "</span>" +
              '<span class="tree-label">(' + esc(v.name) + ")</span>" +
            "</div>" +
            '<span class="pill ' + accelCls + '">' + esc(v.accel.toUpperCase()) + "</span>" +
          "</div>";
      }
    }

    html += '<div class="tree-group-label">Storage</div>';
    const stActive = state.selectedType === "storage" ? " active" : "";
    html +=
      '<div class="tree-item' + stActive + '" data-select="storage">' +
        '<div class="tree-item-left">' +
          '<span style="color:var(--accent)">◉</span>' +
          '<span class="tree-label">local-iso (./iso)</span>' +
        "</div>" +
        '<span class="pill pill-muted">' + state.isos.length + "</span>" +
      "</div>";

    els.tree.innerHTML = html;
  }

  function renderToolbarAndTabs() {
    const vm = currentVM();
    if (state.selectedType === "vm" && vm) {
      const stPill = vm.running
        ? '<span class="pill pill-green">RUNNING (PID ' + vm.pid + ")</span>"
        : '<span class="pill pill-muted">STOPPED</span>';
      const accPill = vm.accel === "kvm"
        ? '<span class="pill pill-green">KVM</span>'
        : '<span class="pill pill-blue">TCG</span>';
      els.selectedLabel.innerHTML =
        "VM " + esc(vm.vmid_formatted) + " (" + esc(vm.name) + ") &nbsp;" + stPill + " " + accPill;

      els.actHostShell.classList.add("hidden");
      els.actHostSep.classList.add("hidden");
      els.actStart.disabled = state.busy || vm.running;
      els.actReboot.disabled = state.busy || !vm.running;
      els.actStop.disabled = state.busy || !vm.running;
      els.actForceStop.disabled = state.busy || !vm.running;
      els.actConsole.disabled = false;
      els.actSSH.disabled = false;

      els.tabsNav.innerHTML =
        '<button type="button" class="tab-btn' + (state.activeTab === "summary" ? " active" : "") + '" data-tab="summary">Summary</button>' +
        '<button type="button" class="tab-btn' + (state.activeTab === "hardware" ? " active" : "") + '" data-tab="hardware">Hardware</button>' +
        '<button type="button" class="tab-btn' + (state.activeTab === "console" ? " active" : "") + '" data-tab="console">Console</button>';
      els.tabsNav.classList.remove("hidden");
    } else if (state.selectedType === "storage") {
      els.selectedLabel.textContent = "Storage 'local-iso' (./iso) — Immagini ISO (" + state.isos.length + ")";
      els.actHostShell.classList.add("hidden");
      els.actHostSep.classList.add("hidden");
      disableAllVMActions();
      els.tabsNav.classList.add("hidden");
    } else {
      const h = state.host;
      els.selectedLabel.textContent = h
        ? "Nodo Host '" + h.hostname + "' — architettura nativa " + h.host_arch
        : "Nodo Host";
      els.actHostShell.classList.remove("hidden");
      els.actHostSep.classList.remove("hidden");
      els.actHostShell.disabled = false;
      disableAllVMActions();

      els.tabsNav.innerHTML =
        '<button type="button" class="tab-btn' + (state.hostTab === "summary" ? " active" : "") + '" data-host-tab="summary">Summary</button>' +
        '<button type="button" class="tab-btn' + (state.hostTab === "shell" ? " active" : "") + '" data-host-tab="shell">&gt;_ Shell</button>';
      els.tabsNav.classList.remove("hidden");
    }
  }

  function disableAllVMActions() {
    els.actStart.disabled = true;
    els.actReboot.disabled = true;
    els.actStop.disabled = true;
    els.actForceStop.disabled = true;
    els.actConsole.disabled = true;
    els.actSSH.disabled = true;
  }

  function openHostShell() {
    state.selectedType = "host";
    state.hostTab = "shell";
    renderTree();
    renderToolbarAndTabs();
    renderContent();
  }

  function renderContent() {
    const wantTermKey = desiredTerminalKey();
    if (!wantTermKey && termSession) {
      destroyTerminalSession();
    } else if (wantTermKey && termSession && termSession.key !== wantTermKey) {
      destroyTerminalSession();
    }

    els.content.classList.toggle("terminal-active", isTerminalViewActive());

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
    if (state.hostTab === "shell") {
      renderHostShellView();
      return;
    }
    renderHostView();
  }

  function renderHostView() {
    const h = state.host;
    if (!h) {
      els.content.innerHTML = '<div class="panel"><div class="panel-body">Caricamento dati host...</div></div>';
      return;
    }

    let cards =
      '<div class="grid-cards">' +
        '<div class="stat-card"><div class="stat-label">Architettura Host (Go)</div>' +
          '<div class="stat-value">' + esc(h.host_arch) + '</div>' +
          '<div class="stat-sub">GOARCH=' + esc(h.goarch) + " • " + h.cpus + " CPU logiche</div></div>" +
        '<div class="stat-card"><div class="stat-label">Accelerazione Hardware</div>' +
          '<div class="stat-value">' + (h.kvm_available ? "KVM Attivo" : "Solo TCG") + '</div>' +
          '<div class="stat-sub">' + esc(h.kvm_device) + (h.kvm_available ? " accessibile R/W" : " non accessibile") + "</div></div>" +
        '<div class="stat-card"><div class="stat-label">Macchine Virtuali</div>' +
          '<div class="stat-value">' + state.vms.filter((v) => v.running).length + " / " + state.vms.length + '</div>' +
          '<div class="stat-sub">In esecuzione / Configurate (01–99)</div></div>' +
        '<div class="stat-card"><div class="stat-label">Directory Laboratorio</div>' +
          '<div class="stat-value" style="font-size:13px;word-break:break-all;">' + esc(h.lab_dir) + '</div>' +
          '<div class="stat-sub" style="display:flex;align-items:center;justify-content:space-between;gap:8px;margin-top:6px;">' +
            '<span>SSH user: ' + esc(h.default_ssh_user) + '</span>' +
            '<button type="button" class="btn btn-sm btn-accent" id="btn-card-host-shell">&gt;_ Shell</button>' +
          "</div></div>" +
      "</div>";

    let rows = "";
    for (const a of h.archs) {
      const accBadge = a.accel === "kvm"
        ? '<span class="pill pill-green">KVM (-cpu ' + esc(a.cpu) + ")</span>"
        : '<span class="pill pill-blue">TCG (-cpu ' + esc(a.cpu) + ")</span>";
      const rtBadge = a.runtime_ready
        ? '<span class="pill pill-green">' + esc(a.runtime_source === "system" ? "sistema (/usr)" : "locale (./runtime)") + "</span>"
        : '<span class="pill pill-red">mancante</span>';
      const rangeStr = String(a.vmid_min).padStart(2, "0") + "–" + String(a.vmid_max).padStart(2, "0");

      rows +=
        "<tr>" +
          '<td class="mono"><strong>' + esc(a.name) + "</strong>" + (a.native_host ? ' <span class="pill pill-amber">host</span>' : "") + "</td>" +
          '<td class="mono">' + rangeStr + "</td>" +
          '<td class="mono">' + esc(a.qemu_bin) + "</td>" +
          "<td>" + accBadge + "</td>" +
          "<td>" + rtBadge + "</td>" +
          '<td class="mono">SSH ' + a.ssh_port + " / SPICE " + a.spice_port + "</td>" +
          "<td>" +
            '<button type="button" class="btn btn-sm" data-quick-arch="' + esc(a.name) + '" data-quick-prof="furnace">Init furnace</button> ' +
            '<button type="button" class="btn btn-sm btn-accent" data-quick-boot="' + esc(a.name) + '">Avvia test</button>' +
          "</td>" +
        "</tr>";
    }

    els.content.innerHTML =
      cards +
      '<div class="panel">' +
        '<div class="panel-header"><span>Runtime Multi-Architettura QEMU + UEFI EDK2</span>' +
        '<span style="color:var(--text-muted);font-weight:400;">KVM sulla propria architettura nativa, TCG sulle altre 3</span></div>' +
        '<table class="pve-table">' +
          "<thead><tr><th>Arch</th><th>VMID</th><th>Binario QEMU</th><th>Modalità</th><th>Runtime</th><th>Porte Default</th><th>Azioni Rapide</th></tr></thead>" +
          "<tbody>" + rows + "</tbody>" +
        "</table>" +
      "</div>";

    const btnCardShell = document.getElementById("btn-card-host-shell");
    if (btnCardShell) {
      btnCardShell.addEventListener("click", openHostShell);
    }
  }

  function renderHostShellView() {
    const h = state.host;
    const hostName = h ? h.hostname : "host";
    const endpointLabel = hostName + " (PTY locale)";

    // Preserva la sessione xterm attiva durante il refresh periodico
    if (termSession && termSession.key === "host" && document.getElementById("xterm-mount")) {
      updateTerminalStatusDOM();
      return;
    }

    els.content.innerHTML =
      '<div class="console-bar">' +
        '<div class="console-cmds">' +
          '<span class="pill pill-blue">&gt;_ Shell Host (' + esc(hostName) + ')</span>' +
          '<span class="pill pill-amber" id="term-conn-pill">◌ Connessione...</span>' +
        "</div>" +
        '<div class="console-cmds">' +
          '<button type="button" class="btn btn-sm" id="btn-term-reconnect">↻ Riconnetti</button>' +
          '<button type="button" class="btn btn-sm" id="btn-term-disconnect">✕ Disconnetti</button>' +
        "</div>" +
      "</div>" +
      '<div class="xterm-panel"><div class="xterm-mount" id="xterm-mount"></div></div>';

    document.getElementById("btn-term-reconnect").addEventListener("click", () => {
      connectTerminalSession("host", "/api/terminal/host", endpointLabel);
    });
    document.getElementById("btn-term-disconnect").addEventListener("click", () => {
      disconnectCurrentTerminal();
    });

    connectTerminalSession("host", "/api/terminal/host", endpointLabel);
  }

  function renderStorageView() {
    let rows = "";
    if (state.isos.length === 0) {
      rows = '<tr><td colspan="5" style="color:var(--text-muted);padding:18px;">Nessun file .iso trovato in ./iso/ (puoi collegare uno storage con <code>ln -s /var/lib/vz/template/iso iso</code>).</td></tr>';
    } else {
      for (const iso of state.isos) {
        const archBadge = iso.arch_hint
          ? '<span class="pill pill-blue">' + esc(iso.arch_hint) + "</span>"
          : '<span class="pill pill-muted">generica</span>';
        rows +=
          "<tr>" +
            '<td class="mono"><strong>' + esc(iso.name) + "</strong></td>" +
            "<td>" + archBadge + "</td>" +
            '<td class="mono">' + esc(iso.size_human) + "</td>" +
            '<td class="mono">' + esc(iso.mod_time.replace("T", " ").slice(0, 19)) + "</td>" +
            "<td>" +
              '<button type="button" class="btn btn-sm btn-accent" data-boot-iso="' + esc(iso.rel_path) + '" data-iso-arch="' + esc(iso.arch_hint || "") + '">▶ Boot in VM</button>' +
            "</td>" +
          "</tr>";
      }
    }

    els.content.innerHTML =
      '<div class="panel">' +
        '<div class="panel-header"><span>Contenuto Storage ./iso/</span><span class="mono">' + state.isos.length + " immagini .iso</span></div>" +
        '<table class="pve-table">' +
          "<thead><tr><th>Nome Immagine ISO</th><th>Architettura</th><th>Dimensione</th><th>Ultima Modifica</th><th>Azioni</th></tr></thead>" +
          "<tbody>" + rows + "</tbody>" +
        "</table>" +
      "</div>";
  }

  function renderVMSummary(vm) {
    const stText = vm.running
      ? "running" + (vm.qmp_status ? " (QMP: " + vm.qmp_status + ")" : "")
      : "stopped";
    const rtLabel = vm.runtime_ready
      ? "pronto (" + (vm.runtime_source === "system" ? "sistema Debian" : "./runtime locale") + ")"
      : "mancante (esegui ./lab setup o ./lab bootstrap " + vm.arch + ")";

    let isoOptions = '<option value="">— Boot da disco qcow2 (nessuna ISO) —</option>';
    for (const iso of state.isos) {
      const tag = iso.arch_hint ? " [" + iso.arch_hint + "]" : "";
      const sel = iso.arch_hint === vm.arch ? " *" : "";
      isoOptions += '<option value="' + esc(iso.rel_path) + '">' + esc(iso.name + tag + " (" + iso.size_human + ")" + sel) + "</option>";
    }

    const quickBootPanel = !vm.running
      ? '<div class="panel">' +
          '<div class="panel-header"><span>Avvio Rapido VM ' + esc(vm.vmid_formatted) + '</span></div>' +
          '<div class="panel-body" style="display:flex;gap:10px;align-items:center;flex-wrap:wrap;">' +
            '<select id="summary-iso-select" class="form-control" style="max-width:420px;">' + isoOptions + "</select>" +
            '<button type="button" class="btn btn-accent" id="btn-summary-start">▶ Avvia VM ' + esc(vm.vmid_formatted) + "</button>" +
          "</div>" +
        "</div>"
      : "";

    els.content.innerHTML =
      '<div class="grid-cards">' +
        '<div class="stat-card"><div class="stat-label">Stato</div>' +
          '<div class="stat-value" style="color:' + (vm.running ? "var(--green)" : "var(--text-muted)") + '">' + esc(stText) + "</div>" +
          '<div class="stat-sub">' + (vm.running ? "PID " + vm.pid + (vm.started_at ? " • " + esc(vm.started_at.slice(11, 19)) : "") : "Pronta all\'avvio in background (-d)") + "</div></div>" +
        '<div class="stat-card"><div class="stat-label">Accelerazione & CPU</div>' +
          '<div class="stat-value">' + esc(vm.accel.toUpperCase()) + " • " + vm.smp + " vCPU</div>" +
          '<div class="stat-sub">machine=' + esc(vm.machine) + " • cpu=" + esc(vm.cpu) + "</div></div>" +
        '<div class="stat-card"><div class="stat-label">Memoria & Disco</div>' +
          '<div class="stat-value">' + esc(vm.ram) + " RAM • " + esc(vm.disk_size) + "</div>" +
          '<div class="stat-sub">Allocato su host: ' + esc(vm.has_disk ? formatBytes(vm.disk_bytes) : "non creato") + "</div></div>" +
        '<div class="stat-card"><div class="stat-label">Accesso SSH & SPICE</div>' +
          '<div class="stat-value">:' + vm.ssh_port + " / :" + vm.spice_port + "</div>" +
          '<div class="stat-sub">ssh ' + esc(vm.ssh_user) + "@127.0.0.1 -p " + vm.ssh_port + "</div></div>" +
      "</div>" +
      quickBootPanel +
      '<div class="panel">' +
        '<div class="panel-header"><span>Riepilogo Configurazione VM ' + esc(vm.vmid_formatted) + " (" + esc(vm.name) + ")</span></div>" +
        '<table class="pve-table">' +
          "<tbody>" +
            '<tr><td class="kv-key">VMID</td><td class="mono">' + esc(vm.vmid_formatted) + "</td></tr>" +
            '<tr><td class="kv-key">Architettura / Profilo</td><td class="mono">' + esc(vm.arch) + " / " + esc(vm.profile) + "</td></tr>" +
            '<tr><td class="kv-key">Emulatore QEMU</td><td class="mono">' + esc(vm.qemu_bin) + " (" + esc(rtLabel) + ")</td></tr>" +
            '<tr><td class="kv-key">ISO Montata</td><td class="mono">' + esc(vm.iso || "Nessuna (boot da disco UEFI)") + "</td></tr>" +
            '<tr><td class="kv-key">Endpoint SSH</td><td class="mono">' + esc(vm.ssh_bind) + ":" + vm.ssh_port + " → guest :22  (<code>./lab ssh " + esc(vm.vmid_formatted) + "</code>)</td></tr>" +
            '<tr><td class="kv-key">Console Grafica SPICE</td><td class="mono">spice://' + esc(vm.spice_host) + ":" + vm.spice_port + "  (<code>./lab connect " + esc(vm.vmid_formatted) + " viewer</code>)</td></tr>" +
          "</tbody>" +
        "</table>" +
      "</div>";

    const btnSumStart = document.getElementById("btn-summary-start");
    if (btnSumStart) {
      btnSumStart.addEventListener("click", () => {
        const isoSel = document.getElementById("summary-iso-select");
        runVMAction(vm.vmid_formatted, "start", { iso: isoSel ? isoSel.value : "" });
      });
    }
  }

  function renderVMHardware(vm) {
    const biosInfo = "EDK2 UEFI (pflash RO + NVRAM dedicata vars.fd: " + (vm.has_nvram ? "presente" : "creata al primo avvio") + ")";
    const diskInfo = "vms/" + vm.arch + "/" + vm.profile + "/disk.qcow2, format=qcow2, size=" + vm.disk_size +
      (vm.has_disk ? " (allocato " + formatBytes(vm.disk_bytes) + ")" : " (da creare)");
    const cdInfo = (vm.iso ? vm.iso : "none") + ", media=cdrom, bus=" + vm.cdrom_bus;

    els.content.innerHTML =
      '<div class="panel">' +
        '<div class="panel-header"><span>Hardware Virtuale QEMU — VM ' + esc(vm.vmid_formatted) + "</span>" +
        '<span class="mono">' + esc(vm.accel.toUpperCase()) + "</span></div>" +
        '<table class="pve-table">' +
          "<tbody>" +
            '<tr><td class="kv-key">Memory</td><td class="mono">' + esc(vm.ram) + "</td></tr>" +
            '<tr><td class="kv-key">Processors</td><td class="mono">' + vm.smp + " (" + esc(vm.cpu) + ", accel=" + esc(vm.accel) + ")</td></tr>" +
            '<tr><td class="kv-key">BIOS / Firmware</td><td class="mono">' + esc(biosInfo) + "</td></tr>" +
            '<tr><td class="kv-key">Machine</td><td class="mono">' + esc(vm.machine) + "</td></tr>" +
            '<tr><td class="kv-key">Display (SPICE)</td><td class="mono">' + esc(vm.display_device) + " (" + esc(vm.display_res) + "), spice=" + esc(vm.spice_host) + ":" + vm.spice_port + ", vdagent=on</td></tr>" +
            '<tr><td class="kv-key">Hard Disk (virtio0)</td><td class="mono">' + esc(diskInfo) + "</td></tr>" +
            '<tr><td class="kv-key">CD/DVD Drive (cd0)</td><td class="mono">' + esc(cdInfo) + "</td></tr>" +
            '<tr><td class="kv-key">Network Device (net0)</td><td class="mono">virtio-net-pci, mode=user (slirp), hostfwd=tcp:' + esc(vm.ssh_bind) + ":" + vm.ssh_port + "-:22</td></tr>" +
            '<tr><td class="kv-key">RNG Device</td><td class="mono">virtio-rng-pci</td></tr>' +
          "</tbody>" +
        "</table>" +
      "</div>";
  }

  function buildConsoleModeSwitchHTML() {
    return (
      '<div class="mode-switch">' +
        '<button type="button" class="mode-switch-btn' + (state.consoleMode === "terminal" ? " active" : "") + '" data-console-mode="terminal">&gt;_ Terminale SSH</button>' +
        '<button type="button" class="mode-switch-btn' + (state.consoleMode === "serial" ? " active" : "") + '" data-console-mode="serial">≡ Log Seriale</button>' +
      "</div>"
    );
  }

  function renderVMConsole(vm) {
    const spiceURI = "spice://" + vm.spice_host + ":" + vm.spice_port;

    if (state.consoleMode === "terminal") {
      const termKey = "vm:" + vm.vmid;
      const wsPath = "/api/terminal/vm/" + encodeURIComponent(vm.vmid_formatted);
      const sshHost = (vm.ssh_bind && vm.ssh_bind !== "0.0.0.0" && vm.ssh_bind !== "::") ? vm.ssh_bind : "127.0.0.1";
      const endpointLabel = vm.ssh_user + "@" + sshHost + ":" + vm.ssh_port;

      // Preserva il terminale attivo durante il polling di stato ogni 3s
      if (termSession && termSession.key === termKey && document.getElementById("xterm-mount")) {
        termSession.endpointLabel = endpointLabel;
        updateTerminalStatusDOM();
        const startBtn = document.getElementById("btn-console-quick-start");
        if (startBtn) {
          startBtn.classList.toggle("hidden", !!vm.running);
        }
        return;
      }

      els.content.innerHTML =
        '<div class="console-bar">' +
          '<div class="console-cmds">' +
            buildConsoleModeSwitchHTML() +
            '<span class="pill pill-amber" id="term-conn-pill">◌ Connessione...</span>' +
          "</div>" +
          '<div class="console-cmds">' +
            '<button type="button" class="btn btn-sm btn-accent' + (vm.running ? " hidden" : "") + '" id="btn-console-quick-start">▶ Avvia VM</button>' +
            '<button type="button" class="btn btn-sm" id="btn-term-reconnect">↻ Riconnetti SSH</button>' +
            '<button type="button" class="btn btn-sm" id="btn-term-disconnect">✕ Disconnetti</button>' +
            '<a class="btn btn-sm" href="' + esc(spiceURI) + '" style="text-decoration:none;" title="Apri client grafico SPICE">SPICE :' + vm.spice_port + "</a>" +
          "</div>" +
        "</div>" +
        '<div class="xterm-panel"><div class="xterm-mount" id="xterm-mount"></div></div>';

      document.getElementById("btn-term-reconnect").addEventListener("click", () => {
        connectTerminalSession(termKey, wsPath, endpointLabel);
      });
      document.getElementById("btn-term-disconnect").addEventListener("click", () => {
        disconnectCurrentTerminal();
      });
      const quickStart = document.getElementById("btn-console-quick-start");
      if (quickStart) {
        quickStart.addEventListener("click", () => {
          runVMAction(vm.vmid_formatted, "start", {});
        });
      }

      connectTerminalSession(termKey, wsPath, endpointLabel);
      return;
    }

    // Modalità Log Seriale (run/<arch>.log)
    const viewerCmd = "./lab connect " + vm.vmid_formatted + " viewer";
    const sshCmd = "./lab ssh " + vm.vmid_formatted;
    const logData = state.logsCache;
    let logText = "Nessun log seriale disponibile per '" + vm.arch + "'. Avvia la VM per registrare l'output della console seriale in run/" + vm.arch + ".log.";
    if (logData && logData.exists) {
      logText = logData.content || "(file di log vuoto — in attesa di output seriale dal guest...)";
    }

    els.content.innerHTML =
      '<div class="console-bar">' +
        '<div class="console-cmds">' +
          buildConsoleModeSwitchHTML() +
          '<a class="btn btn-sm btn-accent" href="' + esc(spiceURI) + '" style="text-decoration:none;">Apri ' + esc(spiceURI) + "</a>" +
          '<button type="button" class="btn btn-sm" data-copy="' + esc(viewerCmd) + '">Copia SPICE</button>' +
          '<button type="button" class="btn btn-sm" data-copy="' + esc(sshCmd) + '">Copia: ' + esc(sshCmd) + "</button>" +
        "</div>" +
        '<div class="console-cmds">' +
          '<label style="font-size:12px;color:var(--text-muted);display:flex;align-items:center;gap:5px;cursor:pointer;">' +
            '<input type="checkbox" id="chk-autofollow" ' + (state.autoFollowLogs ? "checked" : "") + "> Auto-follow (3s)" +
          "</label>" +
          '<button type="button" class="btn btn-sm" id="btn-reload-logs">↻ Ricarica Log</button>' +
        "</div>" +
      "</div>" +
      '<div class="terminal-box" id="serial-terminal">' + esc(logText) + "</div>";

    const term = document.getElementById("serial-terminal");
    if (term) term.scrollTop = term.scrollHeight;

    const chk = document.getElementById("chk-autofollow");
    if (chk) {
      chk.addEventListener("change", () => {
        state.autoFollowLogs = chk.checked;
      });
    }
    const btnReload = document.getElementById("btn-reload-logs");
    if (btnReload) {
      btnReload.addEventListener("click", async () => {
        await fetchCurrentVMLogs();
        renderVMConsole(vm);
      });
    }
  }

  async function runVMAction(targetPath, action, bodyObj) {
    state.busy = true;
    renderToolbarAndTabs();
    try {
      const res = await apiJSON("/api/vms/" + targetPath + "/" + action, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(bodyObj || {}),
      });
      if (res.vmid) {
        state.selectedType = "vm";
        state.selectedVMID = res.vmid;
      }
      showBanner(res.output || ("Operazione '" + action + "' completata."), false);
      await refreshAll(true);
    } catch (err) {
      showBanner("Errore '" + action + "': " + err.message, true);
    } finally {
      state.busy = false;
      renderToolbarAndTabs();
    }
  }

  function openModal(title, innerHTML) {
    els.modalTitle.textContent = title;
    els.modalBody.innerHTML = innerHTML;
    els.modalBackdrop.classList.remove("hidden");
  }

  function closeModal() {
    els.modalBackdrop.classList.add("hidden");
    els.modalBody.innerHTML = "";
  }

  function openCreateOrBootModal(prefArch, prefProfile, prefISO) {
    const h = state.host;
    if (!h) return;
    const archs = h.archs || [];
    const profiles = h.profiles && h.profiles.length ? h.profiles : ["furnace", "test"];
    const selArch = prefArch || h.host_arch || (archs[0] && archs[0].name) || "amd64";
    const selProf = prefProfile || (prefISO ? "test" : "furnace");

    let archOpts = "";
    for (const a of archs) {
      archOpts += '<option value="' + esc(a.name) + '"' + (a.name === selArch ? " selected" : "") + ">" +
        esc(a.name + " — " + a.accel.toUpperCase() + " (" + a.qemu_bin + ")") + "</option>";
    }
    let profOpts = "";
    for (const p of profiles) {
      profOpts += '<option value="' + esc(p) + '"' + (p === selProf ? " selected" : "") + ">" + esc(p) + "</option>";
    }
    let isoOpts = '<option value="">— Nessuna ISO (solo disco qcow2) —</option>';
    for (const iso of state.isos) {
      isoOpts += '<option value="' + esc(iso.rel_path) + '"' + (iso.rel_path === prefISO ? " selected" : "") + ">" +
        esc(iso.name + " (" + iso.size_human + ")") + "</option>";
    }

    openModal(
      "Inizializza / Avvia Macchina Virtuale",
      '<div class="form-row"><label>Architettura</label><select id="m-arch" class="form-control">' + archOpts + "</select></div>" +
      '<div class="form-row"><label>Profilo</label><select id="m-prof" class="form-control">' + profOpts + "</select></div>" +
      '<div class="form-row"><label>Immagine ISO di Boot (opzionale)</label><select id="m-iso" class="form-control">' + isoOpts + "</select></div>" +
      '<div class="modal-actions">' +
        '<button type="button" class="btn" id="m-only-init">Solo Init Disco</button>' +
        '<button type="button" class="btn btn-accent" id="m-init-start">▶ Init & Avvia</button>' +
      "</div>"
    );

    document.getElementById("m-only-init").addEventListener("click", () => {
      const a = document.getElementById("m-arch").value;
      const p = document.getElementById("m-prof").value;
      closeModal();
      runVMAction(encodeURIComponent(a) + "/" + encodeURIComponent(p), "init", {});
    });

    document.getElementById("m-init-start").addEventListener("click", () => {
      const a = document.getElementById("m-arch").value;
      const p = document.getElementById("m-prof").value;
      const iso = document.getElementById("m-iso").value;
      closeModal();
      runVMAction(encodeURIComponent(a) + "/" + encodeURIComponent(p), "start", { iso: iso, auto_init: true });
    });
  }

  function openConnectModal(vm) {
    const cliSSH = "./lab ssh " + vm.vmid_formatted;
    const rawSSH = "ssh -p " + vm.ssh_port + " " + vm.ssh_user + "@127.0.0.1";
    const cliViewer = "./lab connect " + vm.vmid_formatted + " viewer";
    const spiceURI = "spice://" + vm.spice_host + ":" + vm.spice_port;
    const tunnelCmd = "./lab connect " + vm.vmid_formatted + " tunnel";

    openModal(
      "Connessione SSH & SPICE — VM " + vm.vmid_formatted + " (" + vm.name + ")",
      '<div class="form-row"><label>Terminale Web Interattivo (SSH via Browser)</label>' +
        '<div class="code-copy-row"><code>/api/terminal/vm/' + esc(vm.vmid_formatted) + " (" + esc(vm.ssh_user) + "@127.0.0.1:" + vm.ssh_port + ')</code>' +
        '<button type="button" class="btn btn-sm btn-accent" id="m-open-webterm">&gt;_ Apri Console</button></div></div>' +
      '<div class="form-row"><label>SSH tramite Penguins Lab CLI</label>' +
        '<div class="code-copy-row"><code>' + esc(cliSSH) + '</code><button type="button" class="btn btn-sm" data-copy="' + esc(cliSSH) + '">Copia</button></div></div>' +
      '<div class="form-row"><label>SSH diretto OpenSSH</label>' +
        '<div class="code-copy-row"><code>' + esc(rawSSH) + '</code><button type="button" class="btn btn-sm" data-copy="' + esc(rawSSH) + '">Copia</button></div></div>' +
      '<div class="form-row"><label>Console Grafica SPICE (remote-viewer + clipboard vdagent)</label>' +
        '<div class="code-copy-row"><code>' + esc(cliViewer) + '</code><button type="button" class="btn btn-sm" data-copy="' + esc(cliViewer) + '">Copia</button></div>' +
        '<div class="code-copy-row"><code>' + esc(spiceURI) + '</code><a class="btn btn-sm btn-accent" href="' + esc(spiceURI) + '" style="text-decoration:none;">Apri</a></div></div>' +
      '<div class="form-row"><label>Tunnel SSH Remoto per SPICE</label>' +
        '<div class="code-copy-row"><code>' + esc(tunnelCmd) + '</code><button type="button" class="btn btn-sm" data-copy="' + esc(tunnelCmd) + '">Copia</button></div></div>'
    );

    const btnWebTerm = document.getElementById("m-open-webterm");
    if (btnWebTerm) {
      btnWebTerm.addEventListener("click", () => {
        closeModal();
        state.activeTab = "console";
        state.consoleMode = "terminal";
        renderToolbarAndTabs();
        renderContent();
      });
    }
  }

  // Event Delegation
  els.tree.addEventListener("click", async (e) => {
    const item = e.target.closest(".tree-item");
    if (!item) return;
    const kind = item.dataset.select;
    if (kind === "vm") {
      state.selectedType = "vm";
      state.selectedVMID = parseInt(item.dataset.vmid, 10);
      if (state.activeTab === "console" && state.consoleMode === "serial") {
        await fetchCurrentVMLogs();
      }
    } else if (kind === "storage") {
      state.selectedType = "storage";
    } else {
      state.selectedType = "host";
    }
    renderTree();
    renderToolbarAndTabs();
    renderContent();
  });

  els.tabsNav.addEventListener("click", async (e) => {
    const btn = e.target.closest(".tab-btn");
    if (!btn) return;
    if (btn.dataset.hostTab) {
      state.hostTab = btn.dataset.hostTab;
      renderToolbarAndTabs();
      renderContent();
      return;
    }
    if (btn.dataset.tab) {
      state.activeTab = btn.dataset.tab;
      if (state.activeTab === "console" && state.selectedType === "vm" && state.consoleMode === "serial") {
        await fetchCurrentVMLogs();
      }
      renderToolbarAndTabs();
      renderContent();
    }
  });

  document.body.addEventListener("click", async (e) => {
    const modeBtn = e.target.closest("[data-console-mode]");
    if (modeBtn) {
      const nextMode = modeBtn.getAttribute("data-console-mode");
      if (nextMode && nextMode !== state.consoleMode) {
        state.consoleMode = nextMode;
        if (state.consoleMode === "serial" && state.selectedType === "vm") {
          await fetchCurrentVMLogs();
        }
        renderContent();
      }
      return;
    }

    const copyBtn = e.target.closest("[data-copy]");
    if (copyBtn) {
      const txt = copyBtn.getAttribute("data-copy");
      if (navigator.clipboard && navigator.clipboard.writeText) {
        await navigator.clipboard.writeText(txt).catch(() => {});
      }
      showBanner("Copiato negli appunti: " + txt, false);
      return;
    }

    const quickInit = e.target.closest("[data-quick-arch]");
    if (quickInit) {
      const arch = quickInit.getAttribute("data-quick-arch");
      const prof = quickInit.getAttribute("data-quick-prof") || "furnace";
      runVMAction(encodeURIComponent(arch) + "/" + encodeURIComponent(prof), "init", {});
      return;
    }

    const quickBoot = e.target.closest("[data-quick-boot]");
    if (quickBoot) {
      openCreateOrBootModal(quickBoot.getAttribute("data-quick-boot"), "test", "");
      return;
    }

    const bootISO = e.target.closest("[data-boot-iso]");
    if (bootISO) {
      openCreateOrBootModal(bootISO.getAttribute("data-iso-arch") || "", "test", bootISO.getAttribute("data-boot-iso"));
    }
  });

  els.btnRefresh.addEventListener("click", () => refreshAll(false));
  els.btnOpenCreate.addEventListener("click", () => openCreateOrBootModal("", "", ""));
  els.modalClose.addEventListener("click", closeModal);
  els.modalBackdrop.addEventListener("click", (e) => {
    if (e.target === els.modalBackdrop) closeModal();
  });

  els.actHostShell.addEventListener("click", openHostShell);

  els.actStart.addEventListener("click", () => {
    const vm = currentVM();
    if (!vm) return;
    runVMAction(vm.vmid_formatted, "start", {});
  });

  els.actStop.addEventListener("click", () => {
    const vm = currentVM();
    if (!vm) return;
    runVMAction(vm.vmid_formatted, "stop", { force: false });
  });

  els.actForceStop.addEventListener("click", () => {
    const vm = currentVM();
    if (!vm) return;
    runVMAction(vm.vmid_formatted, "stop", { force: true });
  });

  els.actReboot.addEventListener("click", () => {
    const vm = currentVM();
    if (!vm) return;
    runVMAction(vm.vmid_formatted, "reboot", {});
  });

  els.actConsole.addEventListener("click", async () => {
    const vm = currentVM();
    if (!vm) return;
    state.activeTab = "console";
    state.consoleMode = "terminal";
    renderToolbarAndTabs();
    renderContent();
  });

  els.actSSH.addEventListener("click", () => {
    const vm = currentVM();
    if (!vm) return;
    openConnectModal(vm);
  });

  window.addEventListener("beforeunload", destroyTerminalSession);

  // Periodic background refresh
  setInterval(() => {
    if (document.hidden || state.busy) return;
    if (state.selectedType === "vm" && state.activeTab === "console" && state.consoleMode === "serial" && !state.autoFollowLogs) {
      return;
    }
    refreshAll(true);
  }, 3000);

  refreshAll(false);
})();
