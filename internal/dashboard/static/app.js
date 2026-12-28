(() => {
  "use strict";

  const root = document.getElementById("app");
  const state = {
    user: null,
    page: "overview",
    overview: null,
    chats: [],
    selectedChat: "",
    settings: null,
    runtimeConfig: null,
    authorizedUsers: [],
    sudoers: [],
    cookieStatus: null,
    audioChannel: null,
    audioDeliveries: [],
    audioDeliveryCounts: {},
    audioRequestId: createAudioRequestId(),
    noticeTimer: null,
    refreshTimer: null,
  };

  const esc = (value) => String(value ?? "").replace(/[&<>"']/g, (char) => ({
    "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;",
  })[char]);

  async function api(path, options = {}) {
    const formData = typeof FormData !== "undefined" && options.body instanceof FormData;
    const response = await fetch(path, {
      credentials: "same-origin",
      ...options,
      headers: {
        ...(options.body && !formData ? { "Content-Type": "application/json" } : {}),
        ...(options.headers || {}),
      },
    });
    if (response.status === 204) return null;
    let data;
    try {
      data = await response.json();
    } catch {
      if (!response.ok) throw new Error(`Request failed (${response.status})`);
      throw new Error("The server returned an invalid response.");
    }
    if (!response.ok) {
      const error = new Error(data.error || `Request failed (${response.status})`);
      error.status = response.status;
      throw error;
    }
    return data;
  }

  function durationText(seconds) {
    if (!seconds) return "Live / unknown length";
    const value = Math.max(0, Number(seconds) || 0);
    const minutes = Math.floor(value / 60);
    const remainder = Math.floor(value % 60).toString().padStart(2, "0");
    return `${minutes}:${remainder}`;
  }

  function createAudioRequestId() {
    if (window.crypto && typeof window.crypto.randomUUID === "function") {
      return window.crypto.randomUUID();
    }
    const bytes = new Uint8Array(16);
    window.crypto.getRandomValues(bytes);
    return Array.from(bytes, (byte) => byte.toString(16).padStart(2, "0")).join("");
  }

  function notify(message, kind = "success") {
    const box = document.getElementById("notice");
    if (!box) return;
    box.textContent = message;
    box.className = `notice visible ${kind}`;
    clearTimeout(state.noticeTimer);
    state.noticeTimer = setTimeout(() => { box.className = "notice"; }, 5000);
  }

  function applyTheme(theme) {
    document.documentElement.dataset.theme = theme;
    try {
      localStorage.setItem("xeonmusic-dashboard-theme", theme);
    } catch (error) {
      console.warn("Could not save dashboard theme preference.", error);
    }
  }

  function currentTheme() {
    return document.documentElement.dataset.theme
      || "dark";
  }

  async function boot() {
    try {
      state.user = await api("/api/me");
      await loadDashboard();
    } catch (error) {
      state.user = null;
      renderLogin(error.status === 401 ? "" : error.message);
    }
  }

  async function loadDashboard() {
    const [overview, chats] = await Promise.all([
      api("/api/dashboard"),
      api("/api/chats"),
    ]);
    state.overview = overview;
    state.chats = chats;
    if (!state.chats.some((chat) => String(chat.chat_id) === String(state.selectedChat))) {
      state.selectedChat = state.chats.length ? String(state.chats[0].chat_id) : "";
    }
    await loadPageData();
    render();
    scheduleRefresh();
  }

  async function refreshOverview() {
    state.overview = await api("/api/dashboard");
    const active = new Set((state.overview.active_rooms || []).map((room) => String(room.chat_id)));
    state.chats = state.chats.map((chat) => ({ ...chat, active: active.has(String(chat.chat_id)) }));
    if (state.page === "overview") render();
    scheduleRefresh();
  }

  function scheduleRefresh() {
    clearTimeout(state.refreshTimer);
    if (!state.user) return;
    state.refreshTimer = setTimeout(async () => {
      try {
        await refreshOverview();
      } catch (error) {
        notify(error.message, "error");
        scheduleRefresh();
      }
    }, 5000);
  }

  async function loadPageData() {
    if (state.page === "runtime-config") {
      state.runtimeConfig = await api("/api/runtime-config");
      return;
    }
    if (state.page === "cookies") {
      state.cookieStatus = await api("/api/cookies");
      return;
    }
    if (state.page === "delivery") {
      const [audioChannel, deliveries] = await Promise.all([
        api("/api/audio-delivery/channel"),
        api("/api/audio-deliveries"),
      ]);
      state.audioChannel = audioChannel;
      state.audioDeliveries = deliveries.items || [];
      state.audioDeliveryCounts = deliveries.counts || {};
      return;
    }
    if (!state.selectedChat) {
      state.settings = null;
      state.authorizedUsers = [];
      state.sudoers = state.page === "access" ? await api("/api/sudoers") : [];
      return;
    }
    if (state.page === "settings") {
      state.settings = await api(`/api/chats/${encodeURIComponent(state.selectedChat)}/settings`);
    } else if (state.page === "access") {
      const [authorizedUsers, sudoers] = await Promise.all([
        api(`/api/chats/${encodeURIComponent(state.selectedChat)}/authorized-users`),
        api("/api/sudoers"),
      ]);
      state.authorizedUsers = authorizedUsers;
      state.sudoers = sudoers;
    }
  }

  function renderLogin(message = "") {
    clearTimeout(state.refreshTimer);
    root.innerHTML = `<main class="login-shell"><section class="login-card">
      <div class="brand-line"><div class="brand-mark" aria-hidden="true">乂</div><div><div class="brand-name">乂𝛆𝛐𝛈𝐌𝛖𝚜𝛊𝛓</div><div class="brand-subtitle">Music bot dashboard</div></div></div>
      <h1>Sign in</h1><p>Manage your 乂𝛆𝛐𝛈𝐌𝛖𝚜𝛊𝛓 bot, active voice chats, and settings.</p>
      <form class="form-grid" data-form="login">
        <div class="field"><label for="dashboard-username">Username</label><input class="input" id="dashboard-username" name="username" required autocomplete="username"></div>
        <div class="field"><label for="dashboard-password">Password</label><input class="input" id="dashboard-password" name="password" type="password" required autocomplete="current-password"></div>
        <button class="primary-button button-block" type="submit">Sign in</button>
      </form>
      <div class="login-note">Only the configured dashboard account can access this music bot.</div>
      ${message ? `<p class="field-help" role="alert">${esc(message)}</p>` : ""}
    </section></main><div id="notice" class="notice"></div>`;
  }

  function permissionIndicator(value, allowedLabel, deniedLabel, unknownLabel) {
    const known = typeof value === "boolean";
    const status = known ? (value ? "allowed" : "denied") : "unknown";
    const label = known ? (value ? allowedLabel : deniedLabel) : unknownLabel;
    return `<small class="permission-state ${status}"><i aria-hidden="true"></i>${esc(label)}</small>`;
  }

  function sidebar() {
    const pages = [["overview", "Overview"], ["settings", "Chat settings"], ["access", "Access"], ["broadcast", "Broadcast"], ["cookies", "YouTube cookies"], ["delivery", "Audio delivery"], ["runtime-config", "Bot configuration"]];
    return `<aside class="sidebar">
      <div class="brand-line"><div class="brand-mark" aria-hidden="true">乂</div><div><div class="brand-name">乂𝛆𝛐𝛈𝐌𝛖𝚜𝛊𝛓</div><div class="brand-subtitle">CONTROL CENTER</div></div></div>
      <div class="sidebar-label">Workspace</div>
      <div class="workspace-list">${state.chats.length ? state.chats.map((chat) => {
        const initials = chat.title.split(/\s+/).slice(0, 2).map((part) => part[0] || "").join("").toUpperCase();
        return `<button class="workspace-item ${String(chat.chat_id) === String(state.selectedChat) ? "active" : ""}" type="button" data-action="select-group" data-chat-id="${esc(chat.chat_id)}">
          <span class="workspace-icon">${esc(initials || "G")}</span><span class="workspace-copy"><strong>${esc(chat.title)}</strong><small>${esc(chat.chat_id)}</small><span class="workspace-permissions">
            ${permissionIndicator(chat.is_admin, "Bot is admin", "Not an admin", "Admin status unavailable")}
            ${permissionIndicator(chat.can_send_messages, "Can send messages", "Can't send messages", "Message permission unavailable")}
          </span></span><span class="workspace-state ${chat.active ? "online" : ""}"></span>
        </button>`;
      }).join("") : `<div class="workspace-empty">No served groups yet</div>`}</div>
      <div class="sidebar-label navigation-label">Control panel</div>
      <nav class="side-nav" aria-label="Dashboard sections">${pages.map(([id, label], index) =>
        `<button class="side-nav-item ${state.page === id ? "active" : ""}" type="button" data-action="page" data-page="${id}"><span class="side-nav-index">0${index + 1}</span><span>${label}</span></button>`
      ).join("")}</nav>
      <div class="sidebar-footer"><span class="connection-dot"></span><div><strong>Bot service connected</strong><small>Changes sync to Telegram</small></div></div>
    </aside>`;
  }

  function header() {
    const username = state.user && state.user.primary_bot ? `@${state.user.primary_bot}` : "Primary music bot";
    return `<header class="topbar">
      <div class="topbar-left"><span class="topbar-caption">PRIMARY INSTANCE</span><strong class="topbar-title">${esc(username)}</strong></div>
      <div class="topbar-right"><span class="owner-label">OWNER</span>
        <span class="user-chip">${esc(state.user ? state.user.user_id : "")}</span>
        <button class="icon-button" type="button" data-action="theme" aria-label="Toggle color theme">${currentTheme() === "dark" ? "LIGHT" : "DARK"}</button>
        <button class="secondary-button button-small" type="button" data-action="logout">Sign out</button>
      </div>
    </header>`;
  }

  function pageHero(number, tag, title, description) {
    return `<section class="hero-banner">
      <div class="hero-feature"><span class="hero-number">${number}</span><span class="hero-tag">${esc(tag)}</span><h1>${esc(title)}</h1><p>${esc(description)}</p></div>
      <div class="hero-quiet" aria-hidden="true"><span>乂𝛆𝛐𝛈𝐌𝛖𝚜𝛊𝛓</span><i></i><small>CONTROL / ${number}</small></div>
    </section>`;
  }

  function render() {
    if (!state.user) {
      renderLogin();
      return;
    }
    root.innerHTML = `<div class="app-shell">${sidebar()}<div class="workspace-shell">${header()}
      <main class="main-content"><div class="content-wrap">${pageContent()}<div id="notice" class="notice"></div></div></main>
    </div></div>`;
  }

  function pageContent() {
    switch (state.page) {
    case "settings": return renderSettings();
    case "runtime-config": return renderRuntimeConfig();
    case "access": return renderAccess();
    case "broadcast": return renderBroadcast();
    case "cookies": return renderCookies();
    case "delivery": return renderAudioDelivery();
    default: return renderOverview();
    }
  }

  function statCard(label, value, detail, index) {
    return `<article class="stat-card"><div class="stat-top"><span class="stat-label">${esc(label)}</span><span class="stat-index">${esc(index)}</span></div><div class="stat-value">${esc(value)}</div><div class="stat-detail">${esc(detail)}</div></article>`;
  }

  function renderOverview() {
    const overview = state.overview || {};
    const rooms = overview.active_rooms || [];
    return `${pageHero("01", "LIVE MUSIC SYSTEM", "Music control", `Playback overview for ${overview.bot_username ? `@${overview.bot_username}` : "your primary bot"}.`)}
      <div class="overview-toolbar"><span class="live-indicator"><i></i> LIVE TELEGRAM STATUS</span><button class="secondary-button" type="button" data-action="refresh">Refresh data</button></div>
      <section class="stats-grid stats-grid-original">
        ${statCard("SERVED USERS", overview.served_users ?? "—", "Users who started the bot", "03")}
        ${statCard("ACTIVE VOICE CHATS", overview.active_chats ?? 0, "Currently streaming", "04")}
      </section>
      <section class="section-spaced"><div class="section-heading"><div><span class="eyebrow">NOW PLAYING</span><h2>Active voice chats</h2><p>Track status and queue refresh automatically.</p></div><span class="count-chip">${rooms.length} ACTIVE</span></div>
        ${rooms.length ? `<div class="room-grid">${rooms.map(renderRoom).join("")}</div>` : `<div class="empty-state"><strong>No active voice chats</strong>Playback controls will appear here when the bot starts a track.</div>`}
      </section>`;
  }

  function renderRoom(room) {
    const track = room.current;
    const isPaused = room.playback === "paused";
    const queue = room.queue || [];
    return `<article class="music-room">
      <div class="room-heading"><div><span class="eyebrow">GROUP / ${esc(room.chat_id)}</span><h3>${esc(room.chat_title || `Chat ${room.chat_id}`)}</h3></div><span class="status-pill ${room.playback === "playing" ? "" : "off"}">${esc(room.playback)}</span></div>
      ${track ? `<div class="track-panel"><span class="eyebrow">CURRENT TRACK</span><strong class="track-title">${esc(track.title)}</strong>
        <div class="track-meta"><span>${esc(track.requester || "Unknown requester")}</span><span>${durationText(room.position)} / ${durationText(track.duration)}</span></div>
        ${track.duration ? `<progress class="track-progress" max="${esc(track.duration)}" value="${esc(Math.max(0, Math.min(Number(room.position) || 0, Number(track.duration))))}"></progress>` : ""}</div>` : `<div class="empty-state">No current track information.</div>`}
      <div class="quick-actions">
        <button class="primary-button button-small" type="button" data-action="playback" data-command="${isPaused ? "resume" : "pause"}" data-chat-id="${esc(room.chat_id)}">${isPaused ? "Play" : "Pause"}</button>
        <button class="secondary-button button-small" type="button" data-action="playback" data-command="skip" data-chat-id="${esc(room.chat_id)}">Skip track</button>
        <button class="danger-button button-small" type="button" data-action="playback" data-command="stop" data-chat-id="${esc(room.chat_id)}">Stop session</button>
      </div>
      <div class="queue-heading"><h4>Up next</h4><span>${queue.length} TRACKS</span></div>
      ${queue.length ? `<ol class="queue-list">${queue.slice(0, 10).map((item, index) =>
        `<li><span class="queue-index">${String(index + 1).padStart(2, "0")}</span><span class="queue-title">${esc(item.title)}</span><span class="queue-duration">${durationText(item.duration)}</span></li>`
      ).join("")}</ol>${queue.length > 10 ? `<div class="field-help">And ${queue.length - 10} more queued track(s).</div>` : ""}` : `<p class="field-help">Queue is empty.</p>`}
    </article>`;
  }

  function chatPicker() {
    if (!state.chats.length) return `<div class="empty-state"><strong>No served groups</strong>Add this music bot to a group to manage its chat settings.</div>`;
    return `<div class="field"><label for="chat-picker">Group</label><select class="input" id="chat-picker" data-action="select-chat">
      ${state.chats.map((chat) => `<option value="${esc(chat.chat_id)}" ${String(chat.chat_id) === String(state.selectedChat) ? "selected" : ""}>${esc(chat.title)}${chat.active ? " · Playing" : ""}</option>`).join("")}
    </select></div>`;
  }

  function renderSettings() {
    const settings = state.settings;
    return `${pageHero("02", "CHAT CONFIGURATION", "Group settings", "Tune playback permissions and cleanup behavior for each served group.")}
      <section class="settings-panel form-grid">${chatPicker()}
        ${settings ? `<form class="form-grid section-spaced" data-form="settings">
          <div class="field"><label for="admin-mode">Playback permissions</label><select class="input" id="admin-mode" name="admin_mode">
            <option value="admin" ${settings.admin_mode === "admin" ? "selected" : ""}>Admins only</option>
            <option value="adminauth" ${settings.admin_mode === "adminauth" ? "selected" : ""}>Admins and authorized users</option>
            <option value="everyone" ${settings.admin_mode === "everyone" ? "selected" : ""}>Everyone</option>
          </select></div>
          <label class="checkbox-row"><input type="checkbox" name="play_mode_admins_only" ${settings.play_mode_admins_only ? "checked" : ""}> Only group admins can change playback mode</label>
          <label class="checkbox-row"><input type="checkbox" name="thumbnails_disabled" ${settings.thumbnails_disabled ? "checked" : ""}> Disable track thumbnails</label>
          <label class="checkbox-row"><input type="checkbox" name="command_delete" ${settings.command_delete ? "checked" : ""}> Delete command messages</label>
          <label class="checkbox-row"><input type="checkbox" name="clean_mode" ${settings.clean_mode ? "checked" : ""}> Automatically clean old bot messages</label>
          <div class="field"><label for="clean-duration">Clean messages after</label><select class="input" id="clean-duration" name="clean_mode_duration_mins">
            ${[5, 15, 30, 60].map((mins) => `<option value="${mins}" ${Number(settings.clean_mode_duration_mins) === mins ? "selected" : ""}>${mins} minutes</option>`).join("")}
          </select></div>
          <div class="button-row"><button class="primary-button" type="submit">Save settings</button></div>
        </form>` : ""}</section>`;
  }

  function renderRuntimeConfig() {
    const settings = state.runtimeConfig ? state.runtimeConfig.settings : [];
    return `${pageHero("07", "BOT SERVICE", "Bot configuration", "Update supported environment values without editing Render settings. Session strings, database connection/name, encryption key, and Render port stay in Render.")}
      <section class="settings-panel runtime-config-panel">
        <div class="callout warning">Values are encrypted in MongoDB. Secret values are never sent back to this page. Save your changes, then apply them once to restart the bot.</div>
        ${state.runtimeConfig && state.runtimeConfig.restart_pending ? `<div class="runtime-config-apply"><span class="field-help">Saved changes are waiting to be applied.</span><button class="primary-button" type="button" data-action="apply-runtime-config">Apply changes &amp; restart</button></div>` : ""}
        <div class="runtime-config-list">${settings.map((setting) => {
          const source = setting.overridden ? "Dashboard override" : "Render value";
          const placeholder = setting.secret
            ? (setting.configured ? "Saved value hidden; enter a replacement" : "Enter a value")
            : "";
          return `<article class="runtime-config-item">
            <div class="runtime-config-heading"><div><strong>${esc(setting.key)}</strong><span>${esc(setting.label)}</span></div><span class="runtime-config-source ${setting.overridden ? "override" : ""}">${source}</span></div>
            <p class="card-description">${esc(setting.description)}</p>
            <form class="runtime-config-form" data-form="runtime-config">
              <input type="hidden" name="key" value="${esc(setting.key)}">
              <input class="input" name="value" type="${setting.secret ? "password" : "text"}" value="${setting.secret ? "" : esc(setting.value)}" placeholder="${esc(placeholder)}" autocomplete="off" aria-label="${esc(setting.label)} value">
              <button class="secondary-button button-small" type="submit">Save value</button>
              ${setting.can_clear ? `<button class="secondary-button button-small" type="button" data-action="clear-runtime-config" data-key="${esc(setting.key)}">Set empty</button>` : ""}
              ${setting.overridden ? `<button class="danger-button button-small" type="button" data-action="reset-runtime-config" data-key="${esc(setting.key)}">Use Render value</button>` : ""}
            </form>
          </article>`;
        }).join("")}</div>
      </section>`;
  }

  function renderAccess() {
    return `${pageHero("03", "BOT PERMISSIONS", "Access control", "Manage group-level music access and bot-wide sudo users.")}
      ${state.chats.length ? `<div class="settings-panel">${chatPicker()}</div>` : ""}
        <div class="access-grid section-spaced">
          <article class="access-panel"><span class="eyebrow">GROUP LEVEL</span><h2>Authorized users</h2><p class="card-description">These users can control music in the selected group.</p>
            ${state.chats.length ? `<form class="button-row" data-form="add-authorized"><input class="input" name="user_id" type="number" min="1" required placeholder="Telegram user ID"><button class="primary-button" type="submit">Add user</button></form>
              ${renderUserList(state.authorizedUsers, "authorized")}` : `<div class="empty-state">Add this bot to a group to manage its authorized users.</div>`}
          </article>
          <article class="access-panel"><span class="eyebrow">BOT LEVEL</span><h2>Sudo users</h2><p class="card-description">Sudoers have elevated bot-wide access.</p>
            <form class="button-row" data-form="add-sudoer"><input class="input" name="user_id" type="number" min="1" required placeholder="Telegram user ID"><button class="primary-button" type="submit">Add sudoer</button></form>
            ${renderUserList(state.sudoers, "sudoer")}
          </article>
        </div>`;
  }

  function renderUserList(users, kind) {
    if (!users || !users.length) return `<div class="empty-state section-spaced">No ${kind === "sudoer" ? "sudo users" : "authorized users"} added.</div>`;
    return `<ul class="user-list">${users.map((id) => `<li><span>${esc(id)}</span><button class="danger-button button-small" type="button" data-action="remove-user" data-kind="${kind}" data-user-id="${esc(id)}">${kind === "sudoer" ? "Remove sudo" : "Remove"}</button></li>`).join("")}</ul>`;
  }

  function renderBroadcast() {
    const count = state.overview ? state.overview.served_chats : 0;
    return `${pageHero("04", "GROUP MESSAGING", "Broadcast center", "Send an announcement to the groups served by your music bot.")}
      <section class="broadcast-composer"><div class="composer-head"><div><span class="eyebrow">NEW ANNOUNCEMENT</span><h2>Compose message</h2><p>One message, delivered to your served groups.</p></div><div class="recipient-count"><strong>${esc(count)}</strong><span>GROUPS</span></div></div>
        <form class="form-grid" data-form="broadcast">
        <div class="callout warning">This message will be sent to all ${esc(count)} served group(s). It cannot be recalled after delivery begins.</div>
        <div class="broadcast-columns"><div class="broadcast-fields">
          <div class="field"><label for="broadcast-text">Rich message</label>
            <div class="rich-message-toolbar" role="toolbar" aria-label="Message formatting">
              <button class="secondary-button button-small" type="button" data-action="format-broadcast" data-format="bold" aria-label="Bold">Bold</button>
              <button class="secondary-button button-small" type="button" data-action="format-broadcast" data-format="italic" aria-label="Italic">Italic</button>
              <button class="secondary-button button-small" type="button" data-action="format-broadcast" data-format="underline" aria-label="Underline">Underline</button>
              <button class="secondary-button button-small" type="button" data-action="format-broadcast" data-format="strike" aria-label="Strikethrough">Strike</button>
              <button class="secondary-button button-small" type="button" data-action="format-broadcast" data-format="code" aria-label="Code">Code</button>
              <button class="secondary-button button-small" type="button" data-action="format-broadcast" data-format="mark" aria-label="Mark">Mark</button>
              <button class="secondary-button button-small" type="button" data-action="format-broadcast" data-format="spoiler" aria-label="Spoiler">Spoiler</button>
              <button class="secondary-button button-small" type="button" data-action="format-broadcast" data-format="sub" aria-label="Subscript">Sub</button>
              <button class="secondary-button button-small" type="button" data-action="format-broadcast" data-format="sup" aria-label="Superscript">Super</button>
              <button class="secondary-button button-small" type="button" data-action="format-broadcast" data-format="heading" aria-label="Heading">Heading</button>
              <button class="secondary-button button-small" type="button" data-action="format-broadcast" data-format="quote" aria-label="Quote">Quote</button>
              <button class="secondary-button button-small" type="button" data-action="format-broadcast" data-format="link" aria-label="Create link">Create link</button>
              <button class="secondary-button button-small" type="button" data-action="add-broadcast-button">Rich button</button>
            </div>
            <div class="textarea rich-message-editor" id="broadcast-text" contenteditable="true" role="textbox" aria-multiline="true" data-placeholder="Write an update for your music bot groups..."></div>
            <div class="field-help"><span id="broadcast-character-count">0 / 4,096 characters</span> · Select text and use the toolbar. Pasted content is inserted as plain text.</div>
            <div class="broadcast-variables"><span class="field-help">Insert a group-specific value:</span>
              <button class="token-button" type="button" data-action="insert-broadcast-variable" data-value="{groupname}">{groupname}</button>
              <button class="token-button" type="button" data-action="insert-broadcast-variable" data-value="{group}">{group}</button>
              <button class="token-button" type="button" data-action="insert-broadcast-variable" data-value="{time}">{time}</button>
              <span class="field-help">Group name and local time (12-hour) are resolved for each group.</span>
            </div>
          </div>
          <section class="rich-buttons-builder"><div class="rich-buttons-header"><div><h3>Rich buttons</h3><p>Arrange up to eight styled buttons in rows. Computer uploads use Telegram’s standard button layout.</p></div>
            <button class="secondary-button button-small" type="button" data-action="add-broadcast-button">+ Add rich button</button></div>
            <div class="rich-button-columns" aria-hidden="true"><span>BUTTON TEXT</span><span>BUTTON URL</span><span>STYLE</span><span>ROW</span><span>ACTION</span></div>
            <div id="broadcast-button-list"><div class="rich-buttons-empty">No rich buttons added.</div></div>
          </section>
        </div><aside class="telegram-preview" aria-live="polite">
          <div class="preview-heading"><span class="eyebrow">OUTPUT PREVIEW</span><span class="preview-platform">TELEGRAM RICH MESSAGE</span></div>
          <div class="telegram-bubble"><div id="broadcast-preview-text" class="telegram-preview-text">Your formatted message preview appears here.</div>
            <div id="broadcast-preview-buttons" class="telegram-preview-buttons"></div>
          </div>
          <div id="broadcast-preview-help" class="preview-help">The preview updates as you type.</div>
        </aside></div>
        <div class="composer-actions"><span class="field-help">Sent by the primary music bot</span><button class="primary-button" type="submit">Send to groups <span aria-hidden="true">→</span></button></div>
      </form></section>`;
  }

  function renderCookies() {
    const configured = Boolean(state.cookieStatus && state.cookieStatus.has_cookies);
    const remoteLinksConfigured = Boolean(state.cookieStatus && state.cookieStatus.has_remote_links);
    const availableCookieCount = Number(state.cookieStatus && state.cookieStatus.available_cookie_count) || 0;
    const updatedAt = configured && state.cookieStatus.updated_at
      ? new Date(state.cookieStatus.updated_at).toLocaleString()
      : "";
    const remoteLinksUpdatedAt = remoteLinksConfigured && state.cookieStatus.remote_links_updated_at
      ? new Date(state.cookieStatus.remote_links_updated_at).toLocaleString()
      : "";
    return `${pageHero("05", "DOWNLOAD AUTHENTICATION", "YouTube cookies", "Upload a fresh Netscape cookie export for future music downloads.")}
      <section class="cookie-settings-panel">
        <div class="cookie-status-card"><span class="connection-dot ${configured ? "" : "inactive"}"></span><div><strong>${configured ? "Dashboard cookies are active" : "No dashboard cookie uploaded"}</strong>
          <small>${configured ? `Updated ${esc(updatedAt)}` : "Existing COOKIES_LINK or local cookie files are still used."}</small></div></div>
        <div class="cookie-status-card"><span class="connection-dot ${remoteLinksConfigured ? "" : "inactive"}"></span><div>
          <strong>${remoteLinksConfigured ? `${esc(state.cookieStatus.remote_link_count)} remote COOKIES_LINK entr${state.cookieStatus.remote_link_count === 1 ? "y" : "ies"} active` : "No dashboard remote cookie links configured"}</strong>
          <small>${remoteLinksConfigured ? `Updated ${esc(remoteLinksUpdatedAt)}. Link values are write-only.` : "Add Batbin paste links below; their values are never shown back."}</small></div></div>
        <div class="cookie-status-card"><span class="connection-dot ${availableCookieCount > 0 ? "" : "inactive"}"></span><div>
          <strong>${availableCookieCount > 0 ? `${availableCookieCount} cookie file${availableCookieCount === 1 ? "" : "s"} detected` : "No cookie files detected"}</strong>
          <small>${availableCookieCount > 0 ? "Cookie files are available to yt-dlp; expired or invalid cookies can still be rejected." : "Upload a cookie file, add dashboard remote links, or check COOKIES_LINK and local files."}</small></div></div>
        <form class="form-grid cookie-upload-form" data-form="cookie-links">
          <div class="field"><label for="cookie-links">Remote COOKIES_LINK</label><textarea class="textarea" id="cookie-links" name="links" maxlength="12000" placeholder="https://batbin.me/paste_id"></textarea>
            <div class="field-help">Paste one or more HTTPS Batbin links, separated by spaces or new lines. Each paste must contain a Netscape-format cookie file.</div></div>
          <div class="cookie-actions">
            <button class="primary-button" type="submit">Save and activate remote links</button>
            <a class="secondary-button cookie-batbin-link" href="https://batbin.me/" target="_blank" rel="noopener noreferrer">Open Batbin</a>
            <button class="danger-button" type="button" data-action="clear-cookie-links" ${remoteLinksConfigured ? "" : "disabled"}>Remove remote links</button>
          </div>
        </form>
        <form class="form-grid cookie-upload-form" data-form="cookies" enctype="multipart/form-data">
          <div class="field"><label for="cookie-file">Netscape cookies.txt file</label><input class="input" id="cookie-file" name="cookie_file" type="file" accept=".txt,text/plain" required>
            <div class="field-help">Maximum 2 MiB. The file is stored on the bot host and is never shown back in the dashboard.</div></div>
          <div class="cookie-actions"><button class="primary-button" type="submit">Save and use for downloads</button>
            <button class="danger-button" type="button" data-action="clear-cookies" ${configured ? "" : "disabled"}>Remove uploaded cookies</button></div>
        </form>
        <div class="callout cookie-note">An uploaded cookie file takes priority; dashboard remote links are preferred over environment links. Changes apply immediately without editing environment variables or GitHub. Protect cookie data like a password; YouTube cookies expire periodically.</div>
      </section>`;
  }

  function renderAudioDelivery() {
    const channel = state.audioChannel || {};
    const counts = state.audioDeliveryCounts || {};
    const items = state.audioDeliveries || [];
    if (!state.audioRequestId) state.audioRequestId = createAudioRequestId();
    return `${pageHero("06", "AUTHORIZED AUDIO DELIVERY", "Channel audio", "Upload audio you own or are licensed to distribute, then deliver it through this music bot.")}
      <div class="audio-delivery-grid">
        <section class="delivery-panel">
          <div class="section-heading"><div><span class="eyebrow">DESTINATION</span><h2>Telegram channel</h2><p>The bot validates its channel membership and posting permission before saving.</p></div>
            <span class="status-pill ${channel.configured ? "" : "off"}">${channel.configured ? "CONNECTED" : "SETUP REQUIRED"}</span></div>
          <form class="form-grid" data-form="audio-channel">
            <div class="field"><label for="audio-channel-id">Channel ID</label><input class="input" id="audio-channel-id" name="channel_id" type="number" step="1" required placeholder="-1001234567890" value="${esc(channel.channel_id || "")}">
              <div class="field-help">Use the numeric ID of a channel where this bot can post.</div></div>
            <button class="primary-button" type="submit">Save and verify channel</button>
          </form>
        </section>
        <section class="delivery-panel">
          <div class="section-heading"><div><span class="eyebrow">UPLOAD</span><h2>Send an MP3</h2><p>Only audio files uploaded from this dashboard are accepted. No URL or video downloads.</p></div></div>
          <form class="form-grid" data-form="audio-delivery" enctype="multipart/form-data">
            <input type="hidden" name="request_id" value="${esc(state.audioRequestId)}">
            <div class="field"><label for="audio-file">MP3 audio file</label><input class="input" id="audio-file" name="audio_file" type="file" accept=".mp3,audio/mpeg" required>
              <div class="field-help">MP3 only, maximum 50 MiB. The temporary server copy is removed after delivery.</div></div>
            <div class="field"><label for="audio-title">Title</label><input class="input" id="audio-title" name="title" maxlength="64" placeholder="Uses the filename when blank"></div>
            <div class="field"><label for="audio-performer">Performer</label><input class="input" id="audio-performer" name="performer" maxlength="64" placeholder="Optional"></div>
            <label class="checkbox-row"><input type="checkbox" name="rights_confirmed" value="true" required> I own this audio or have permission to distribute it to this channel.</label>
            <div class="callout warning">Delivery posts publicly to channel ${esc(channel.channel_id || "not configured")}. A Telegram timeout can leave the result uncertain, so check the channel before trying again.</div>
            <button class="primary-button" type="submit" ${channel.configured ? "" : "disabled"}>Upload and send audio</button>
          </form>
        </section>
      </div>
      <section class="section-spaced"><div class="section-heading"><div><span class="eyebrow">DELIVERY HISTORY</span><h2>Recent uploads</h2><p>Telegram message IDs are recorded only after Telegram confirms delivery.</p></div><button class="secondary-button button-small" type="button" data-action="refresh-audio-deliveries">Refresh</button></div>
        <div class="stats-grid audio-delivery-stats">
          ${statCard("DELIVERED", counts.sent || 0, "Telegram confirmed", "01")}
          ${statCard("IN PROGRESS", (counts.queued || 0) + (counts.sending || 0), "Queued or sending", "02")}
          ${statCard("CHECK REQUIRED", counts.delivery_uncertain || 0, "Verify channel before retrying", "03")}
        </div>
        ${items.length ? `<div class="delivery-history">${items.map((item) => `<article class="delivery-history-row">
          <div class="delivery-history-title"><strong>${esc(item.title)}</strong><small>${esc(item.file_name)} · ${esc(new Date(item.created_at).toLocaleString())}</small></div>
          <span class="status-pill ${item.status === "sent" ? "" : "off"}">${esc(item.status.replaceAll("_", " ").toUpperCase())}</span>
          <span class="delivery-message-id">${item.telegram_message_id ? `MESSAGE ${esc(item.telegram_message_id)}` : item.error ? esc(item.error) : "—"}</span>
        </article>`).join("")}</div>` : `<div class="empty-state">No audio has been uploaded through this dashboard yet.</div>`}
      </section>`;
  }

  function readBroadcastButtons() {
    const list = document.getElementById("broadcast-button-list");
    if (!list) return [];
    return Array.from(list.querySelectorAll(".rich-button-entry")).map((entry) => ({
      text: entry.querySelector('[data-rich-field="text"]').value,
      url: entry.querySelector('[data-rich-field="url"]').value,
      style: entry.querySelector('[data-rich-field="style"]').value,
      row: Number(entry.querySelector('[data-rich-field="row"]').value),
    }));
  }

  function renderRichButtonList(buttons) {
    const list = document.getElementById("broadcast-button-list");
    if (!list) return;
    if (!buttons.length) {
      list.innerHTML = `<div class="rich-buttons-empty">No rich buttons added.</div>`;
      return;
    }

    const maxRow = Math.min(8, Math.max(1, ...buttons.map((button) => Number(button.row) || 1)) + 1);
    list.innerHTML = buttons.map((button, index) => `<div class="rich-button-entry" data-button-index="${index}">
      <label class="rich-button-field"><span>Button text</span><input class="input" data-rich-field="text" aria-label="Button ${index + 1} text" maxlength="64" placeholder="Join" value="${esc(button.text)}"></label>
      <label class="rich-button-field"><span>Button URL</span><input class="input" data-rich-field="url" aria-label="Button ${index + 1} URL" type="url" maxlength="2048" placeholder="https://example.com" value="${esc(button.url)}"></label>
      <label class="rich-button-field"><span>Style</span><select class="input" data-rich-field="style" aria-label="Button ${index + 1} style">
        <option value="link" ${button.style === "link" ? "selected" : ""}>Default</option>
        <option value="primary" ${button.style === "primary" ? "selected" : ""}>Primary</option>
        <option value="success" ${button.style === "success" ? "selected" : ""}>Success</option>
        <option value="danger" ${button.style === "danger" ? "selected" : ""}>Danger</option>
      </select></label>
      <label class="rich-button-field"><span>Row</span><select class="input" data-rich-field="row" aria-label="Button ${index + 1} row">
        ${Array.from({ length: maxRow }, (_, row) => row + 1).map((row) =>
          `<option value="${row}" ${Number(button.row) === row ? "selected" : ""}>Row ${String(row).padStart(2, "0")}</option>`
        ).join("")}
      </select></label>
      <button class="danger-button button-small rich-button-remove" type="button" data-action="remove-broadcast-button" data-button-index="${index}" aria-label="Remove button ${index + 1}">×</button>
    </div>`).join("");
  }

  function updateBroadcastPreview() {
    const editor = document.getElementById("broadcast-text");
    const previewText = document.getElementById("broadcast-preview-text");
    const previewButtons = document.getElementById("broadcast-preview-buttons");
    const previewHelp = document.getElementById("broadcast-preview-help");
    const characterCount = document.getElementById("broadcast-character-count");
    if (!editor || !previewText || !previewButtons || !previewHelp) return;

    const richMessage = serializeRichMessage(editor);
    previewText.innerHTML = richMessage.html || "Your message preview appears here.";
    if (characterCount) {
      characterCount.textContent = `${richMessage.plainText.length.toLocaleString()} / 4,096 characters`;
      characterCount.classList.toggle("over-limit", richMessage.plainText.length > 4096);
    }
    const buttons = readBroadcastButtons();
    const readyButtons = buttons.filter((button) => button.text.trim() && button.url.trim());
    const rows = new Map();
    readyButtons.forEach((button) => {
      const row = Number(button.row) || 1;
      if (!rows.has(row)) rows.set(row, []);
      rows.get(row).push(button);
    });
    previewButtons.innerHTML = Array.from(rows.keys()).sort((a, b) => a - b).map((row) =>
      `<div class="telegram-rich-button-row">${rows.get(row).map((button) =>
        `<button class="telegram-rich-button style-${esc(button.style)}" type="button" disabled>${esc(button.text)}</button>`
      ).join("")}</div>`
    ).join("");
    previewHelp.textContent = richMessage.plainText.length > 4096
      ? "The message exceeds Telegram's 4,096-character limit."
      : buttons.some((button) => Boolean(button.text.trim()) !== Boolean(button.url.trim()))
        ? "Complete or remove each button before sending."
        : readyButtons.length
          ? "Buttons in the same row appear side by side in the rich message."
          : /\{(?:groupname|group|time)\}/.test(richMessage.html)
            ? "Group variables are resolved for each served group when the broadcast is sent."
          : "Formatted text and buttons are previewed as they will appear in Telegram.";
  }

  function serializeRichMessage(rootNode) {
    const formats = {
      b: "b", strong: "b", i: "i", em: "i", u: "u", ins: "u",
      s: "s", strike: "s", del: "s", code: "code", pre: "pre",
      blockquote: "blockquote", mark: "mark", sub: "sub", sup: "sup",
      h1: "h1", h2: "h2", h3: "h3", h4: "h4", h5: "h5", h6: "h6",
      "tg-spoiler": "tg-spoiler",
    };
    const escapeText = (value) => String(value).replace(/[&<>]/g, (char) => ({
      "&": "&amp;", "<": "&lt;", ">": "&gt;",
    })[char]).replace(/\r\n|\r|\n/g, "<br/>");
    const escapeAttribute = (value) => escapeText(value).replace(/"/g, "&quot;");
    const safeURL = (value) => {
      try {
        const url = new URL(value);
        return url.protocol === "https:" || url.protocol === "http:" ? url.href : "";
      } catch {
        return "";
      }
    };
    const visit = (node) => {
      if (node.nodeType === Node.TEXT_NODE) {
        return { html: escapeText(node.nodeValue || ""), text: node.nodeValue || "" };
      }
      if (node.nodeType !== Node.ELEMENT_NODE) return { html: "", text: "" };

      const tag = node.tagName.toLowerCase();
      if (tag === "br") return { html: "<br/>", text: "\n" };
      if (tag === "img" || tag === "script" || tag === "style" || tag === "iframe") {
        return { html: "", text: "" };
      }
      const blockTag = /^(blockquote|h[1-6])$/.test(tag);

      const children = Array.from(node.childNodes).map(visit);
      const innerHTML = children.map((child) => child.html).join("");
      const innerText = children.map((child) => child.text).join("");
      if (tag === "div" || tag === "p" || tag === "li") {
        return { html: `${innerHTML}<br/>`, text: `${innerText}\n` };
      }
      if (tag === "a") {
        const href = safeURL(node.getAttribute("href") || "");
        if (href) {
          return {
            html: `<a href="${escapeAttribute(href)}">${innerHTML}</a>`,
            text: innerText,
          };
        }
        return { html: innerHTML, text: innerText };
      }
      const normalized = tag === "span" && node.classList.contains("tg-spoiler")
        ? "tg-spoiler"
        : formats[tag];
      if (!normalized) {
        return { html: `${innerHTML}${blockTag ? "<br/>" : ""}`, text: `${innerText}${blockTag ? "\n" : ""}` };
      }
      return {
        html: `<${normalized}>${innerHTML}</${normalized}>${blockTag ? "<br/>" : ""}`,
        text: `${innerText}${blockTag ? "\n" : ""}`,
      };
    };
    const result = Array.from(rootNode.childNodes).map(visit);
    return {
      html: result.map((part) => part.html).join("").replace(/(?:<br\/>)+$/, "").trim(),
      plainText: result.map((part) => part.text).join("").trim(),
    };
  }

  function applyBroadcastFormat(format) {
    const editor = document.getElementById("broadcast-text");
    if (!editor) return;
    const tags = {
      bold: "b",
      italic: "i",
      underline: "u",
      strike: "s",
      code: "code",
      spoiler: "tg-spoiler",
      mark: "mark",
      sub: "sub",
      sup: "sup",
      heading: "h3",
      quote: "blockquote",
      link: "a",
    };
    const tag = tags[format];
    if (!tag) return;
    let href = "";
    if (tag === "a") {
      const entered = window.prompt("Enter an HTTP or HTTPS link URL:", "https://");
      if (entered === null || entered.trim() === "") return;
      try {
        const url = new URL(entered.trim());
        if (url.protocol !== "https:" && url.protocol !== "http:") throw new Error("unsupported scheme");
        href = url.href;
      } catch {
        notify("Use a complete HTTP or HTTPS link.", "error");
        return;
      }
    }

    editor.focus();
    const selection = window.getSelection();
    if (!selection) return;
    const hasEditorSelection = selection.rangeCount > 0 && editor.contains(selection.anchorNode);
    const range = hasEditorSelection ? selection.getRangeAt(0) : document.createRange();
    if (!hasEditorSelection) {
      range.selectNodeContents(editor);
      range.collapse(false);
    }
    const wrapper = document.createElement(tag);
    if (tag === "a") wrapper.setAttribute("href", href);
    const contents = range.extractContents();
    if (contents.childNodes.length) {
      wrapper.appendChild(contents);
    } else {
      wrapper.appendChild(document.createTextNode(tag === "a" ? "link text" : ""));
    }
    range.insertNode(wrapper);
    const nextRange = document.createRange();
    if (wrapper.textContent === "") {
      nextRange.setStart(wrapper.firstChild, 0);
    } else {
      nextRange.selectNodeContents(wrapper);
      nextRange.collapse(false);
    }
    nextRange.collapse(true);
    selection.removeAllRanges();
    selection.addRange(nextRange);
    updateBroadcastPreview();
  }

  function insertBroadcastVariable(value) {
    const editor = document.getElementById("broadcast-text");
    if (!editor) return;
    editor.focus();
    const selection = window.getSelection();
    if (!selection) return;
    const hasEditorSelection = selection.rangeCount > 0 && editor.contains(selection.anchorNode);
    const range = hasEditorSelection ? selection.getRangeAt(0) : document.createRange();
    if (!hasEditorSelection) {
      range.selectNodeContents(editor);
      range.collapse(false);
    }
    range.deleteContents();
    const token = document.createTextNode(value);
    range.insertNode(token);
    range.setStartAfter(token);
    range.collapse(true);
    selection.removeAllRanges();
    selection.addRange(range);
    updateBroadcastPreview();
  }

  function pasteBroadcastText(event) {
    const editor = event.target.closest("#broadcast-text");
    if (!editor) return;
    event.preventDefault();
    const plainText = event.clipboardData ? event.clipboardData.getData("text/plain") : "";
    const selection = window.getSelection();
    if (!selection || !selection.rangeCount) return;
    const range = selection.getRangeAt(0);
    range.deleteContents();
    const textNode = document.createTextNode(plainText);
    range.insertNode(textNode);
    range.setStartAfter(textNode);
    range.collapse(true);
    selection.removeAllRanges();
    selection.addRange(range);
    updateBroadcastPreview();
  }

  function addBroadcastButton() {
    const buttons = readBroadcastButtons();
    if (buttons.length >= 8) {
      notify("A broadcast can have at most 8 rich buttons.", "error");
      return;
    }
    const row = Math.min(8, Math.max(0, ...buttons.map((button) => Number(button.row) || 0)) + 1);
    buttons.push({ text: "", url: "", style: "link", row });
    renderRichButtonList(buttons);
    updateBroadcastPreview();
    document.querySelector("#broadcast-button-list .rich-button-entry:last-child [data-rich-field='text']")?.focus();
  }

  async function onClick(event) {
    if (event.target.closest("#broadcast-preview-text a")) {
      event.preventDefault();
      return;
    }
    const button = event.target.closest("[data-action]");
    if (!button) return;
    const action = button.dataset.action;
    try {
      if (action === "page") {
        state.page = button.dataset.page;
        if (state.page === "settings") state.settings = null;
        if (state.page === "access") {
          state.authorizedUsers = [];
          state.sudoers = [];
        }
        render();
        await loadPageData();
        render();
      } else if (action === "logout") {
        await api("/api/auth/logout", { method: "POST", body: "{}" });
        state.user = null;
        state.overview = null;
        state.chats = [];
        render();
      } else if (action === "theme") {
        applyTheme(currentTheme() === "dark" ? "light" : "dark");
        render();
      } else if (action === "refresh") {
        await loadDashboard();
        notify("Dashboard refreshed.");
      } else if (action === "select-group") {
        state.selectedChat = button.dataset.chatId;
        await loadPageData();
        render();
      } else if (action === "add-broadcast-button") {
        addBroadcastButton();
      } else if (action === "format-broadcast") {
        applyBroadcastFormat(button.dataset.format);
      } else if (action === "insert-broadcast-variable") {
        insertBroadcastVariable(button.dataset.value);
      } else if (action === "remove-broadcast-button") {
        const buttons = readBroadcastButtons();
        const index = Number(button.dataset.buttonIndex);
        if (Number.isInteger(index) && index >= 0 && index < buttons.length) {
          buttons.splice(index, 1);
          renderRichButtonList(buttons);
          updateBroadcastPreview();
        }
      } else if (action === "clear-cookies") {
        if (!window.confirm("Remove the dashboard-uploaded cookies? Existing COOKIES_LINK files will remain available.")) return;
        await api("/api/cookies", { method: "DELETE" });
        state.cookieStatus = await api("/api/cookies");
        render();
        notify("Dashboard cookies removed.");
      } else if (action === "clear-cookie-links") {
        if (!window.confirm("Remove the dashboard-managed remote cookie links? Environment COOKIES_LINK remains unchanged.")) return;
        await api("/api/cookies/links", { method: "DELETE" });
        state.cookieStatus = await api("/api/cookies");
        render();
        notify("Dashboard remote cookie links removed.");
      } else if (action === "refresh-audio-deliveries") {
        await loadPageData();
        render();
        notify("Audio delivery history refreshed.");
      } else if (action === "clear-runtime-config") {
        await api("/api/runtime-config", {
          method: "PUT",
          body: JSON.stringify({ key: button.dataset.key, value: "" }),
        });
        state.runtimeConfig = await api("/api/runtime-config");
        render();
        notify("Empty value saved. Apply changes to restart the bot.");
      } else if (action === "reset-runtime-config") {
        await api(`/api/runtime-config/${encodeURIComponent(button.dataset.key)}`, { method: "DELETE" });
        state.runtimeConfig = await api("/api/runtime-config");
        render();
        notify("Reset to the Render environment value. Apply changes to restart the bot.");
      } else if (action === "apply-runtime-config") {
        button.disabled = true;
        button.textContent = "Restarting…";
        await api("/api/runtime-config/restart", { method: "POST", body: "{}" });
        notify("Applying saved configuration and restarting the bot.");
        setTimeout(() => window.location.reload(), 5000);
      } else if (action === "playback") {
        const command = button.dataset.command;
        if (command === "stop" && !window.confirm("Stop playback and leave this voice chat?")) return;
        const label = button.textContent;
        button.disabled = true;
        button.textContent = command === "skip" ? "Skipping…" : "Working…";
        try {
          await api(`/api/chats/${encodeURIComponent(button.dataset.chatId)}/playback`, {
            method: "POST", body: JSON.stringify({ action: command }),
          });
          await refreshOverview();
          notify(`${command[0].toUpperCase()}${command.slice(1)} request sent.`);
        } finally {
          if (button.isConnected) {
            button.disabled = false;
            button.textContent = label;
          }
        }
      } else if (action === "remove-user") {
        const userID = encodeURIComponent(button.dataset.userId);
        if (button.dataset.kind === "sudoer") {
          await api(`/api/sudoers/${userID}`, { method: "DELETE" });
        } else {
          await api(`/api/chats/${encodeURIComponent(state.selectedChat)}/authorized-users/${userID}`, { method: "DELETE" });
        }
        await loadPageData();
        render();
        notify("Access updated.");
      }
    } catch (error) {
      notify(error.message, "error");
    }
  }

  async function onChange(event) {
    if (event.target.matches('input[name="audio_file"]')) {
      state.audioRequestId = createAudioRequestId();
      const requestID = event.target.form && event.target.form.elements.request_id;
      if (requestID) requestID.value = state.audioRequestId;
      return;
    }
    if (!event.target.matches('[data-action="select-chat"]')) return;
    state.selectedChat = event.target.value;
    try {
      await loadPageData();
      render();
    } catch (error) {
      notify(error.message, "error");
    }
  }

  async function onSubmit(event) {
    const form = event.target.closest("form[data-form]");
    if (!form) return;
    event.preventDefault();
    const kind = form.dataset.form;
    const data = new FormData(form);
    const submit = form.querySelector('[type="submit"]');
    if (submit) submit.disabled = true;
    try {
      if (kind === "login") {
        await api("/api/auth/login", {
          method: "POST",
          body: JSON.stringify({ username: data.get("username"), password: data.get("password") }),
        });
        state.user = await api("/api/me");
        state.page = "overview";
        await loadDashboard();
      } else if (kind === "settings") {
        const saved = await api(`/api/chats/${encodeURIComponent(state.selectedChat)}/settings`, {
          method: "PATCH",
          body: JSON.stringify({
            admin_mode: data.get("admin_mode"),
            play_mode_admins_only: form.elements.play_mode_admins_only.checked,
            thumbnails_disabled: form.elements.thumbnails_disabled.checked,
            command_delete: form.elements.command_delete.checked,
            clean_mode: form.elements.clean_mode.checked,
            clean_mode_duration_mins: Number(data.get("clean_mode_duration_mins")),
          }),
        });
        state.settings = saved;
        render();
        notify("Chat settings saved.");
      } else if (kind === "runtime-config") {
        const key = String(data.get("key") || "");
        const value = String(data.get("value") || "");
        const setting = state.runtimeConfig && state.runtimeConfig.settings.find((item) => item.key === key);
        if (setting && setting.secret && !value) {
          notify("Enter a new secret value, or use the clear/reset action.", "error");
          return;
        }
        await api("/api/runtime-config", {
          method: "PUT",
          body: JSON.stringify({ key, value }),
        });
        state.runtimeConfig = await api("/api/runtime-config");
        render();
        notify("Value saved. Apply changes to restart the bot.");
      } else if (kind === "add-authorized") {
        state.authorizedUsers = await api(`/api/chats/${encodeURIComponent(state.selectedChat)}/authorized-users`, {
          method: "POST", body: JSON.stringify({ user_id: String(data.get("user_id")).trim() }),
        });
        render();
        notify("Authorized user added.");
      } else if (kind === "add-sudoer") {
        state.sudoers = await api("/api/sudoers", {
          method: "POST", body: JSON.stringify({ user_id: String(data.get("user_id")).trim() }),
        });
        render();
        notify("Sudo user added.");
      } else if (kind === "broadcast") {
        const richMessage = serializeRichMessage(form.querySelector("#broadcast-text"));
        const text = richMessage.html;
        if (!richMessage.plainText) {
          notify("Write a message before sending.", "error");
          return;
        }
        if (richMessage.plainText.length > 4096) {
          notify("Telegram messages are limited to 4,096 characters.", "error");
          return;
        }
        const buttons = readBroadcastButtons().map((button) => ({
          text: button.text.trim(),
          url: button.url.trim(),
          style: button.style,
          row: button.row,
        }));
        const partialButton = buttons.some((button) => Boolean(button.text) !== Boolean(button.url));
        if (partialButton) {
          notify("Complete or remove each rich button before sending.", "error");
          return;
        }
        const readyButtons = buttons.filter((button) => button.text && button.url);
        const targets = state.overview ? state.overview.served_chats : 0;
        if (!window.confirm(`Send this announcement to ${targets} served group(s)?`)) return;
        const result = await api("/api/broadcasts", {
          method: "POST", body: JSON.stringify({ text, buttons: readyButtons }),
        });
        form.reset();
        form.querySelector("#broadcast-text").replaceChildren();
        renderRichButtonList([]);
        updateBroadcastPreview();
        notify(`Broadcast started for ${result.target_chats} group(s).`);
      } else if (kind === "cookies") {
        const file = data.get("cookie_file");
        if (!(file instanceof File) || file.size === 0) {
          notify("Choose a non-empty Netscape cookies.txt file.", "error");
          return;
        }
        await api("/api/cookies", { method: "POST", body: data });
        state.cookieStatus = await api("/api/cookies");
        form.reset();
        render();
        notify("Cookies saved and active for future downloads.");
      } else if (kind === "cookie-links") {
        const links = String(data.get("links") || "").trim();
        await api("/api/cookies/links", {
          method: "POST",
          body: JSON.stringify({ links }),
        });
        state.cookieStatus = await api("/api/cookies");
        render();
        notify("Remote cookie links downloaded, validated, and activated.");
      } else if (kind === "audio-channel") {
        const saved = await api("/api/audio-delivery/channel", {
          method: "PUT",
          body: JSON.stringify({ channel_id: Number(data.get("channel_id")) }),
        });
        state.audioChannel = saved;
        render();
        notify("Channel verified and saved.");
      } else if (kind === "audio-delivery") {
        const file = data.get("audio_file");
        if (!(file instanceof File) || file.size === 0) {
          notify("Choose a non-empty MP3 file.", "error");
          return;
        }
        const channelID = state.audioChannel ? state.audioChannel.channel_id : "unknown";
        if (!window.confirm(`Send "${String(data.get("title") || file.name)}" to channel ${channelID}?`)) return;
        const queued = await api("/api/audio-deliveries", { method: "POST", body: data });
        let result = queued;
        const deadline = Date.now() + 10 * 60 * 1000;
        while (result.status === "queued" || result.status === "sending") {
          if (Date.now() >= deadline) break;
          await new Promise((resolve) => setTimeout(resolve, 1500));
          result = await api(`/api/audio-deliveries/${encodeURIComponent(queued.id)}`);
        }
        await loadPageData();
        if (result.status === "sent") {
          state.audioRequestId = createAudioRequestId();
          render();
          notify(`Audio delivered. Telegram message ID: ${result.telegram_message_id}`);
        } else if (result.status === "delivery_uncertain") {
          render();
          notify("Telegram did not confirm the result. Check the channel before sending the same audio again.", "error");
        } else {
          render();
          notify("Delivery is still processing. Refresh the history to check its status.", "error");
        }
      }
    } catch (error) {
      notify(error.message, "error");
    } finally {
      if (submit && submit.isConnected) submit.disabled = false;
    }
  }

  root.addEventListener("click", onClick);
  root.addEventListener("change", onChange);
  root.addEventListener("input", updateBroadcastPreview);
  root.addEventListener("mousedown", (event) => {
    if (event.target.closest('[data-action="format-broadcast"], [data-action="insert-broadcast-variable"]')) event.preventDefault();
  });
  root.addEventListener("paste", pasteBroadcastText);
  root.addEventListener("submit", onSubmit);

  try {
    const storedTheme = localStorage.getItem("xeonmusic-dashboard-theme");
    if (storedTheme === "light" || storedTheme === "dark") applyTheme(storedTheme);
  } catch (error) {
    console.warn("Could not read dashboard theme preference.", error);
  }

  boot();
})();
