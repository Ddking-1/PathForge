(() => {
  "use strict";

  const $ = (sel) => document.querySelector(sel);
  const state = { data: null, tab: "overview", adminToken: localStorage.getItem("pf_admin_token") || "", socket: null, retry: 0 };
  let toastId = 0;

  const esc = (v) => String(v == null ? "" : v)
    .replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;").replace(/'/g, "&#39;");

  const shortId = (id) => (id ? String(id).slice(0, 8) : "");
  const bytes = (n) => {
    n = Number(n) || 0;
    if (n < 1024) return n + " B";
    const units = ["KB", "MB", "GB", "TB"];
    let i = -1;
    do { n /= 1024; i++; } while (n >= 1024 && i < units.length - 1);
    return n.toFixed(n >= 10 ? 0 : 1) + " " + units[i];
  };
  const ago = (ts) => {
    if (!ts) return "–";
    const s = Math.max(0, Math.floor(Date.now() / 1000 - ts));
    if (s < 5) return "most";
    if (s < 60) return s + " mp";
    if (s < 3600) return Math.floor(s / 60) + " perc";
    return Math.floor(s / 3600) + " óra";
  };

  function toast(text, kind) {
    const el = document.createElement("div");
    el.className = "toast" + (kind === "error" ? " error" : "");
    el.textContent = text;
    el.dataset.id = String(++toastId);
    $("#toasts").appendChild(el);
    setTimeout(() => el.remove(), kind === "error" ? 6000 : 4200);
  }

  async function api(path, opts = {}) {
    const headers = Object.assign({ "Accept": "application/json" }, opts.headers || {});
    if (state.adminToken) headers["X-Admin-Token"] = state.adminToken;
    let body = opts.body;
    if (body && typeof body === "object" && !(body instanceof Blob) && !(body instanceof File)) {
      headers["Content-Type"] = "application/json";
      body = JSON.stringify(body);
    }
    const res = await fetch(path, { method: opts.method || (body ? "POST" : "GET"), headers, body });
    let data = null;
    const ct = res.headers.get("Content-Type") || "";
    if (ct.includes("application/json")) data = await res.json().catch(() => null);
    if (!res.ok) {
      const msg = (data && (data.error || data.message)) || ("HTTP " + res.status);
      if (res.status === 401 && state.adminToken) {
        state.adminToken = "";
        localStorage.removeItem("pf_admin_token");
      }
      throw new Error(msg);
    }
    return data;
  }

  function setAdminToken(token) {
    state.adminToken = token || "";
    if (token) localStorage.setItem("pf_admin_token", token);
    else localStorage.removeItem("pf_admin_token");
  }

  async function refresh() {
    let data;
    try {
      data = await api("/api/state");
    } catch (err) {
      $("#net-dot").className = "dot off";
      $("#net-state").textContent = "A helyi API nem elérhető";
      console.error("[api]", err);
      return;
    }
    try {
      render(data);
    } catch (err) {
      // A megjelenítési hiba nem jelenti azt, hogy az API nem elérhető.
      console.error("[render]", err);
      $("#net-dot").className = "dot off";
      $("#net-state").textContent = "Megjelenítési hiba";
    }
  }

  function arr(v) { return Array.isArray(v) ? v : []; }

  /* ---------------- render ---------------- */

  function render(input) {
    // A Go nil szeleteket null-ként küldhet; a felület mindig tömböt vár.
    const data = Object.assign({}, input, {
      ips: arr(input.ips), methods: arr(input.methods), peers: arr(input.peers),
      chat: arr(input.chat), games: arr(input.games), running: arr(input.running),
      remote_games: arr(input.remote_games), files: arr(input.files),
      downloads: arr(input.downloads), hints: arr(input.hints),
      routes: arr(input.routes), blocked: arr(input.blocked), logs: arr(input.logs),
      discovery: input.discovery || {},
    });
    state.data = data;
    renderNetBanner(data);
    const ver = $("#ver");
    if (ver && data.version) ver.textContent = data.version;
    const name = data.name || "";
    $("#gate").classList.toggle("hidden", !!name);
    if (!name) {
      setTimeout(() => $("#gate-name").focus(), 60);
    }
    $("#user-chip").textContent = name || "Névtelen";
    $("#net-dot").className = "dot " + (data.peers.some(p => p.connected) ? "ok" : "");
    const connected = data.peers.filter(p => p.connected).length;
    $("#net-state").textContent = connected > 0
      ? connected + " peer kapcsolódva"
      : (data.net_mode === "off"
        ? "Hálózat kikapcsolva"
        : (data.udp_only
          ? "Tűzfal-barát mód (UDP)"
          : (data.discovery && data.discovery.running ? "Keresés a hálózaton…" : "Felderítés indul…")));
    $("#user-chip").title = data.hostname + " · " + data.ips.join(", ");

    renderOverview(data);
    renderPeers(data);
    renderRoutes(data);
    renderHints(data);
    renderGames(data);
    renderChat(data);
    renderFiles(data);
    renderAdmin(data);
    renderBadges(data);
  }

  function renderNetBanner(d) {
    const banner = $("#net-banner");
    if (!banner) return;
    const off = d.net_mode === "off";
    const udp = d.net_mode === "udp";
    banner.classList.toggle("hidden", !(off || udp));
    banner.classList.toggle("info", udp);
    if (off || udp) {
      $("#net-banner-text").textContent = d.listen_note || d.firewall_text || "";
      $("#net-banner-title").textContent = udp ? "Tűzfal-barát mód." : "Hálózati mód kikapcsolva.";
    }
    $("#net-enable").textContent = udp ? "Teljes hálózati mód (TCP) bekapcsolása" : "Hálózati mód bekapcsolása";
  }

  function renderBadges(data) {
    $("#games-badge").textContent = String(data.running.length || 0);
    $("#chat-badge").textContent = String(data.chat.length || 0);
    $("#game-admin-chip").textContent = "Game Admin: " + (data.game_admin ? "igen" : "nem");
  }

  function renderOverview(d) {
    $("#my-name").textContent = d.name || "–";
    $("#my-host").textContent = d.hostname || "–";
    $("#my-os").textContent = (d.os || "") + " " + (d.os_version || "");
    $("#my-ips").textContent = d.ips.join(", ") || "–";
    $("#my-public").textContent = d.public_ip ? d.public_ip + (d.public_udp ? ":" + d.public_udp : "") : "nincs (STUN)";
    $("#my-ports").textContent = d.listen_on === false
      ? "passzív mód (nincs figyelő port)"
      : "TCP " + d.tcp_port + " · QUIC " + (d.quic_port || "–") + " · Web " + d.web_port;
    $("#room").textContent = d.room || "lan";
    $("#peer-count").textContent = String(d.peers.filter(p => p.connected).length) + " / " + String(d.peers.length);
    $("#stun").textContent = d.stun_status || "–";
    const ds = d.discovery || {};
    const on = [];
    if (ds.broadcast) on.push("broadcast");
    if (ds.multicast4) on.push("multicast4");
    if (ds.multicast6) on.push("IPv6");
    if (ds.mdns) on.push("mDNS");
    if (ds.registry) on.push("registry");
    if (ds.passive) on.push("passzív");
    if (ds.stun) on.push("STUN");
    if (ds.quic) on.push("QUIC");
    if (ds.hole_punch) on.push("hole punch");
    $("#discovery").textContent = on.length ? on.join(" · ") : "indul…";
    $("#last-seen").textContent = ds.last_recv ? ago(ds.last_recv) : "–";
    $("#my-methods").innerHTML = (d.methods || []).map(m => `<span class="pill on">${esc(m)}</span>`).join("");
    $("#downloads-dir").textContent = d.downloads_dir || "";
    $("#files-dir").textContent = d.downloads_dir || "";
    $("#peer-select").innerHTML = d.peers.map(p =>
      `<option value="${esc(p.id)}">${esc(p.name)}${p.connected ? "" : " (offline)"}</option>`).join("");
    $("#peer-select").disabled = !d.peers.length;
  }

  function renderPeers(d) {
    const host = $("#peers");
    if (!d.peers.length) {
      host.innerHTML = `<p class="empty">Még nincs felderített peer. Indíts PathForge-ot egy másik gépen, vagy adj meg egy tippet.</p>`;
      $("#peers-updated").textContent = "";
      return;
    }
    $("#peers-updated").textContent = "frissítve: " + new Date().toLocaleTimeString("hu-HU");
    host.innerHTML = d.peers.map(p => `
      <article class="peer ${p.connected ? "online" : ""}">
        <header>
          <div>
            <div class="name">${esc(p.name)}</div>
            <div class="id">${esc(shortId(p.id))}${p.addr ? " · " + esc(p.addr) : ""}</div>
          </div>
          <span class="state ${p.connected ? "online" : "offline"}">${p.connected ? "online" : "látott"}</span>
        </header>
        <div class="meta">
          <span>Eszköz</span><span>${esc(p.hostname || "–")}</span>
          <span>Rendszer</span><span>${esc((p.os || "") + " " + (p.os_version || ""))}</span>
          <span>IP-k</span><span>${esc((p.ips || []).join(", ") || p.addr || "–")}</span>
          <span>Publikus</span><span>${esc(p.public_ip || "–")}</span>
          <span>Kapcsolat</span><span>${esc(p.conn_type || (p.connected ? "–" : "nincs"))}</span>
          <span>Ping</span><span>${p.rtt_ms ? p.rtt_ms + " ms" : "–"}</span>
          <span>Játék</span><span>${esc(p.game || "–")}</span>
          <span>Jog</span><span>${p.game_admin ? "Game Admin" : "játékos"}</span>
        </div>
        <div class="methods">${(p.methods || []).map(m => `<span class="pill">${esc(m)}</span>`).join("")}</div>
      </article>`).join("");
  }

  function renderRoutes(d) {
    const body = $("#routes tbody");
    if (!d.routes || !d.routes.length) {
      body.innerHTML = `<tr><td colspan="5" class="empty">Nincs mentett útvonal.</td></tr>`;
      return;
    }
    body.innerHTML = d.routes.slice(0, 15).map(r => `
      <tr>
        <td>${esc(r.name || shortId(r.peer_id))}</td>
        <td class="mono">${esc(r.protocol)}${r.via ? " · relay" : ""}</td>
        <td class="mono">${esc(r.addr)}:${esc(r.port)}</td>
        <td>${r.rtt_ms ? r.rtt_ms + " ms" : "–"}</td>
        <td>${r.success ? "✔ sikeres" : "✖ " + r.failures + " hiba"}</td>
      </tr>`).join("");
  }

  function renderHints(d) {
    const list = $("#hints");
    if (!d.hints || !d.hints.length) {
      list.innerHTML = `<li class="empty">Nincs tipp.</li>`;
      return;
    }
    list.innerHTML = d.hints.slice(-12).reverse().map(h => `
      <li><span>${esc(h.ip)}${h.port ? ":" + h.port : ""}${h.name ? " · " + esc(h.name) : ""}</span>
      <span>${esc(h.source)} · ${ago(h.ts)}</span></li>`).join("");
  }

  function renderGames(d) {
    const host = $("#games");
    const remotesByKey = {};
    (d.remote_games || []).forEach(g => {
      if (g.state === "hosting") remotesByKey[g.game_key] = g;
    });
    if (!d.games.length) {
      host.innerHTML = `<p class="empty">A játéklista betöltése folyamatban…</p>`;
      return;
    }
    host.innerHTML = d.games.map(g => {
      const remote = remotesByKey[g.key];
      const job = g.download_job;
      const pills = [];
      pills.push(`<span class="pill">${esc(g.protocol.toUpperCase())} · ${g.port}</span>`);
      pills.push(`<span class="pill ${g.detected ? "on" : ""}">${g.detected ? "telepítve" : "hiányzik"}</span>`);
      if (g.dedicated) pills.push(`<span class="pill">dedikált szerver</span>`);
      if (!g.no_account) pills.push(`<span class="pill">fiók kellhet</span>`);
      let actions = "";
      if (g.hosting) {
        actions += `<button class="btn danger small" data-stop="${esc(g.key)}">Leállítás</button>`;
      } else if (remote) {
        actions += `<button class="btn primary small" data-join="${esc(remote.host_id)}">Csatlakozás – ${esc(remote.host_name)}</button>`;
      } else if (g.detected) {
        actions += `<button class="btn primary small" data-host="${esc(g.key)}" title="Hosztolás a szobában – admin/Game Admin jog nélkül">Hosztolás</button>`;
        actions += `<button class="btn small" data-host="${esc(g.key)}" data-self="1" title="Csak helyben indul, a szoba nem látja">Saját játék</button>`;
      } else if (g.auto_install) {
        actions += `<button class="btn primary small" data-download="${esc(g.key)}" ${job && (job.state === "downloading" || job.state === "extracting") ? "disabled" : ""}>Automata letöltés</button>`;
        actions += `<a class="btn small" href="${esc(g.download)}" target="_blank" rel="noopener">Kézi letöltés</a>`;
      } else {
        actions += `<a class="btn small" href="${esc(g.download)}" target="_blank" rel="noopener">Letöltési oldal</a>`;
      }
      if (g.joined) actions += `<button class="btn danger small" data-stop="${esc(g.key)}">Kilépés</button>`;
      let progress = "";
      if (job) {
        const pct = Math.max(0, Math.min(100, job.percent || 0));
        const status = job.state === "error" ? "hiba: " + (job.error || "") :
          job.state === "done" ? "kész" :
          (job.state === "extracting" ? "kicsomagolás…" : bytes(job.done) + " / " + (job.total ? bytes(job.total) : "?"));
        progress = `<div class="progress"><i style="width:${pct}%"></i></div><div class="status">${esc(status)}</div>`;
      }
      // Útvonal / PathFind tunnel kijelzés + tűzfal-figyelmeztetés + élő szerver-log.
      let route = "", logPanel = "";
      if (g.route) {
        const cls = /tunnel|adapt/i.test(g.route) ? "tag-tunnel" : "tag-lan";
        route = `<div class="route-line"><span class="route-tag ${cls}">${esc(g.route)}</span>` +
          (g.route_note ? `<span class="route-note">${esc(g.route_note)}</span>` : "") + `</div>`;
      }
      if (g.hosting && g.firewall_ok === false) {
        route += `<div class="fw-warn">⚠️ A Windows tűzfal engedélyt kérhet a LAN/publikus játékosoknak. Engedélyezd egyszer a hálózati hozzáférést, vagy a helyi játékosoknak a 127.0.0.1 címet kell használniuk.</div>`;
      }
      if (g.hosting && g.server_log) {
        logPanel = `<div class="game-log-wrap"><div class="game-log-head">Élő szerver-terminál <span class="muted tiny">(frissül)</span></div>` +
          `<pre class="game-log" data-logkey="${esc(g.key)}">betöltés…</pre></div>`;
      }
      return `
        <article class="game ${g.detected ? "" : "missing"}">
          <header>
            <div><div class="name">${esc(g.name)}</div><div class="genre">${esc(g.genre)}</div></div>
            <span class="${g.detected ? "tag-ready" : "tag-missing"}">${g.detected ? "✔ kész" : "letöltendő"}</span>
          </header>
          <p class="note">${esc(g.note)}</p>
          ${g.server_name ? `<p class="srvname">Játékon belüli szervernév: <strong>${esc(g.server_name)}</strong></p>` : ""}
          <div class="pill-row">${pills.join("")}</div>
          ${route}
          ${progress}
          <div class="actions">${actions}</div>
          ${logPanel}
        </article>`;
    }).join("");
    refreshGameLogs();
  }

  // Élő szerver-terminál: a hosztolt játékok logját tölti be és frissíti.
  async function refreshGameLogs() {
    const nodes = document.querySelectorAll(".game-log[data-logkey]");
    for (const node of nodes) {
      const key = node.dataset.logkey;
      try {
        const res = await fetch("/api/games/log?key=" + encodeURIComponent(key), { headers: { "Accept": "text/plain" } });
        if (!res.ok) { node.textContent = "Nincs még kimenet (a szerver indul)…"; continue; }
        const text = await res.text();
        const nearBottom = node.scrollHeight - node.scrollTop - node.clientHeight < 40;
        node.textContent = text && text.trim() ? text : "Nincs még kimenet…";
        if (nearBottom) node.scrollTop = node.scrollHeight;
      } catch (_) { /* csendben */ }
    }
  }
  setInterval(() => { if (document.querySelector(".game-log[data-logkey]")) refreshGameLogs(); }, 2500);

  function renderChat(d) {
    const log = $("#chat-list");
    const nearBottom = log.scrollHeight - log.scrollTop - log.clientHeight < 60;
    if (!d.chat.length) {
      log.innerHTML = `<p class="empty">Még nincs üzenet.</p>`;
    } else {
      log.innerHTML = d.chat.slice(-120).map(m => {
        const mine = m.from_id === d.id || m.from === d.name;
        return `<div class="msg ${mine ? "mine" : ""}">
          <div class="who">${esc(m.from)}<span class="when">${ago(m.ts)}</span></div>
          <div class="text">${esc(m.text)}</div>
        </div>`;
      }).join("");
    }
    $("#chat-count").textContent = d.chat.length + " üzenet";
    if (nearBottom) log.scrollTop = log.scrollHeight;
  }

  function renderFiles(d) {
    const body = $("#files tbody");
    if (!d.files || !d.files.length) {
      body.innerHTML = `<tr><td colspan="5" class="empty">Még nincs átvitel.</td></tr>`;
      return;
    }
    body.innerHTML = d.files.slice().reverse().map(f => `
      <tr>
        <td>${esc(f.name)}${f.path ? `<div class="tiny muted">${esc(f.path)}</div>` : ""}</td>
        <td>${f.direction === "in" ? "fogadás" : f.direction === "out" ? "küldés" : "helyi"}</td>
        <td>${bytes(f.size)}</td>
        <td>${esc(f.from || "–")}</td>
        <td>${f.status === "done" ? "✔ kész" : esc(f.status)}</td>
      </tr>`).join("");
  }

  function renderAdmin(d) {
    const locked = !d.is_admin;
    $("#admin-locked").classList.toggle("hidden", !locked);
    $("#admin-panel").classList.toggle("hidden", locked);
    if (!locked) {
      $("#admin-ttl").textContent = "Admin munkamenet: még " + Math.max(0, Math.round(d.admin_ttl / 60)) + " perc";
      const host = $("#admin-peers");
      const list = d.peers.filter(p => p.connected);
      if (!list.length) {
        host.innerHTML = `<p class="empty">Nincs kapcsolódó kliens.</p>`;
      } else {
        host.innerHTML = list.map(p => `
          <div class="admin-peer">
            <div class="head">
              <div><strong>${esc(p.name)}</strong> <span class="id">${esc(shortId(p.id))}</span></div>
              <span class="state online">${p.rtt_ms ? p.rtt_ms + " ms" : "online"}</span>
            </div>
            <div class="metrics">
              <span class="pill">${esc(p.hostname || "–")}</span>
              <span class="pill">${esc((p.os || "") + " " + (p.os_version || ""))}</span>
              <span class="pill">${esc(p.conn_type || "–")}</span>
              <span class="pill">${esc((p.ips || []).join(", ") || "–")}</span>
              ${p.public_ip ? `<span class="pill">wan ${esc(p.public_ip)}</span>` : ""}
              <span class="pill">${p.game ? "játék: " + esc(p.game) : "nincs játék"}</span>
              <span class="pill ${p.game_admin ? "on" : ""}">${p.game_admin ? "Game Admin" : "játékos"}</span>
            </div>
            <div class="actions">
              <button class="btn small" data-role="${esc(p.id)}" data-enabled="${p.game_admin ? "0" : "1"}">${p.game_admin ? "Jog elvétele" : "Game Admin adása"}</button>
              <button class="btn danger small" data-kick="${esc(p.id)}">Kirúgás</button>
            </div>
          </div>`).join("");
      }
      const blocked = $("#admin-blocked");
      if (!d.blocked || !d.blocked.length) {
        blocked.innerHTML = `<li class="empty">Nincs aktív kitiltás.</li>`;
      } else {
        blocked.innerHTML = d.blocked.map(b => `
          <li><span>${esc(b.name)} · ${esc(shortId(b.id))}</span>
          <span>${Math.ceil(b.seconds / 60)} perc <button class="btn small" data-unblock="${esc(b.id)}">feloldás</button></span></li>`).join("");
      }
      $("#self-admin-btn").textContent = d.game_admin ? "Game Admin jog visszavonása" : "Game Admin jog kérése";
    }
  }

  /* ---------------- events ---------------- */

  $("#gate-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    const name = $("#gate-name").value.trim();
    $("#gate-error").textContent = "";
    try {
      const data = await api("/api/name", { body: { name } });
      render(data);
      toast("Üdv, " + data.name + "!");
    } catch (err) {
      $("#gate-error").textContent = err.message;
    }
  });

  $("#tabs").addEventListener("click", (e) => {
    const btn = e.target.closest(".tab");
    if (!btn) return;
    state.tab = btn.dataset.tab;
    document.querySelectorAll(".tab").forEach(t => t.classList.toggle("active", t === btn));
    document.querySelectorAll(".panel").forEach(p => p.classList.toggle("active", p.id === "tab-" + state.tab));
  });

  $("#admin-open").addEventListener("click", () => {
    document.querySelector('.tab[data-tab="admin"]').click();
  });

  $("#net-enable").addEventListener("click", async () => {
    const btn = $("#net-enable");
    btn.disabled = true;
    try {
      const res = await api("/api/network/start", { method: "POST" });
      if (res && res.state) render(res.state);
      toast("Hálózati mód bekapcsolva.");
    } catch (err) {
      toast("Nem sikerült: " + err.message, true);
    } finally {
      btn.disabled = false;
    }
  });

  $("#hint-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    const input = $("#hint-input");
    const target = input.value.trim();
    if (!target) return;
    try {
      await api("/api/hint", { body: { target } });
      input.value = "";
      toast("Tipp elindítva: " + target);
      refresh();
    } catch (err) { toast(err.message, "error"); }
  });

  $("#chat-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    const input = $("#chat-input");
    const text = input.value.trim();
    if (!text) return;
    input.value = "";
    try {
      await api("/api/chat", { body: { text } });
      refresh();
    } catch (err) { toast(err.message, "error"); }
  });

  $("#games").addEventListener("click", async (e) => {
    const host = e.target.closest("[data-host]");
    const join = e.target.closest("[data-join]");
    const stop = e.target.closest("[data-stop]");
    const dl = e.target.closest("[data-download]");
    try {
      if (host) {
        const solo = host.dataset.self === "1";
        toast(solo ? "Játék indítása (saját mód)…" : "Játék indítása a szobában…");
        await api("/api/games/host", { body: { key: host.dataset.host, solo } });
        toast(solo ? "Játék elindult (saját mód)." : "Játék elindítva, a szoba látja.");
      } else if (join) {
        toast("Csatlakozás…");
        await api("/api/games/join", { body: { host_id: join.dataset.join } });
        toast("Csatlakozás elindítva.");
      } else if (stop) {
        await api("/api/games/stop", { body: { key: stop.dataset.stop } });
        toast("Játék leállítva.");
      } else if (dl) {
        toast("Letöltés indult: " + dl.dataset.download);
        await api("/api/games/download", { body: { key: dl.dataset.download } });
      }
      refresh();
    } catch (err) { toast(err.message, "error"); }
  });

  $("#admin-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    $("#admin-error").textContent = "";
    try {
      const data = await api("/api/admin/login", { body: { key: $("#admin-key").value } });
      setAdminToken(data.token);
      render(data.state);
      $("#admin-key").value = "";
      toast("Admin felület feloldva.");
    } catch (err) {
      $("#admin-error").textContent = err.message;
    }
  });

  $("#admin-logout").addEventListener("click", async () => {
    try { await api("/api/admin/logout", { method: "POST" }); } catch (_) {}
    setAdminToken("");
    refresh();
    toast("Admin munkamenet lezárva.");
  });

  $("#restart-btn").addEventListener("click", async () => {
    if (!confirm("Újraindítod a hálózati szobát? Minden kapcsolat bontódik.")) return;
    try {
      await api("/api/admin/restart", { method: "POST" });
      toast("Szoba újraindítva.");
      setTimeout(refresh, 800);
    } catch (err) { toast(err.message, "error"); }
  });

  $("#self-admin-btn").addEventListener("click", async () => {
    const enable = !(state.data && state.data.game_admin);
    try {
      await api("/api/self/gameadmin", { body: { enabled: enable } });
      toast(enable ? "Game Admin jog bekapcsolva." : "Game Admin jog kikapcsolva.");
      refresh();
    } catch (err) { toast(err.message, "error"); }
  });

  $("#admin-peers").addEventListener("click", async (e) => {
    const role = e.target.closest("[data-role]");
    const kick = e.target.closest("[data-kick]");
    try {
      if (role) {
        await api("/api/admin/role", { body: { peer_id: role.dataset.role, enabled: role.dataset.enabled === "1" } });
        toast("Game Admin jog frissítve.");
      } else if (kick) {
        if (!confirm("Biztosan kirúgod ezt a klienst?")) return;
        await api("/api/admin/kick", { body: { peer_id: kick.dataset.kick, reason: "admin döntés" } });
        toast("Kliens kirúgva.");
      }
      refresh();
    } catch (err) { toast(err.message, "error"); }
  });

  $("#admin-blocked").addEventListener("click", async (e) => {
    const btn = e.target.closest("[data-unblock]");
    if (!btn) return;
    try {
      await api("/api/admin/unblock", { body: { peer_id: btn.dataset.unblock } });
      toast("Kitiltás feloldva.");
      refresh();
    } catch (err) { toast(err.message, "error"); }
  });

  /* ---------------- file transfer ---------------- */

  async function uploadFile(file) {
    const sendTo = $("#send-to-peer").checked ? $("#peer-select").value : "";
    const q = new URLSearchParams({ name: file.name });
    if (sendTo) q.set("peer", sendTo);
    try {
      const res = await fetch("/api/files?" + q.toString(), {
        method: "POST",
        headers: { "X-Filename": file.name, "X-Admin-Token": state.adminToken },
        body: file
      });
      const data = await res.json().catch(() => null);
      if (!res.ok) throw new Error((data && data.error) || ("HTTP " + res.status));
      toast("Fájl feltöltve: " + file.name);
    } catch (err) {
      toast("Feltöltési hiba: " + err.message, "error");
    }
  }

  async function uploadFiles(list) {
    for (const file of Array.from(list)) {
      await uploadFile(file);
    }
    refresh();
  }

  $("#file-input").addEventListener("change", (e) => {
    if (e.target.files && e.target.files.length) uploadFiles(e.target.files);
    e.target.value = "";
  });

  ["dragenter", "dragover"].forEach(ev => window.addEventListener(ev, (e) => {
    if (!Array.from(e.dataTransfer.types || []).includes("Files")) return;
    e.preventDefault();
    $("#drop-overlay").classList.remove("hidden");
  }));
  ["dragleave", "drop"].forEach(ev => window.addEventListener(ev, (e) => {
    if (ev === "dragleave" && e.relatedTarget) return;
    e.preventDefault();
    $("#drop-overlay").classList.add("hidden");
  }));
  window.addEventListener("drop", (e) => {
    if (e.dataTransfer && e.dataTransfer.files && e.dataTransfer.files.length) {
      uploadFiles(e.dataTransfer.files);
    }
  });

  /* ---------------- realtime ---------------- */

  function connectWS() {
    if (state.socket) { try { state.socket.close(); } catch (_) {} }
    const proto = location.protocol === "https:" ? "wss" : "ws";
    const url = proto + "://" + location.host + "/ws" + (state.adminToken ? "?token=" + encodeURIComponent(state.adminToken) : "");
    let ws;
    try { ws = new WebSocket(url); } catch (_) { return; }
    state.socket = ws;
    ws.onmessage = (ev) => {
      try {
        const msg = JSON.parse(ev.data);
        if (msg.type === "state" && msg.state) render(msg.state);
        if (msg.type === "event" && msg.event) {
          if (msg.event.type === "toast") toast(String(msg.event.data || "Értesítés"), /hiba|kick/i.test(String(msg.event.data)) ? "error" : "");
          if (msg.event.type === "download") refresh();
        }
      } catch (_) {}
    };
    ws.onclose = () => {
      state.socket = null;
      state.retry = Math.min(state.retry + 1, 6);
      setTimeout(connectWS, 800 * state.retry);
    };
    ws.onopen = () => { state.retry = 0; };
  }

  refresh();
  connectWS();
  setInterval(refresh, 7000);
})();
