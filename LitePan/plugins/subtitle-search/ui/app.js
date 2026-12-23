(() => {
  "use strict";

  const $ = (selector, root = document) => root.querySelector(selector);
  const $$ = (selector, root = document) => [...root.querySelectorAll(selector)];
  const escapeHTML = (value) => String(value ?? "").replace(/[&<>"']/g, (char) => ({
    "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;",
  }[char]));

  const params = new URLSearchParams(window.location.search);
  document.documentElement.dataset.theme = params.get("theme") === "dark" ? "dark" : "light";

  const LANGUAGE_LABELS = { all: "全部语言", simp: "简体中文", trad: "繁体中文", bilingual: "中英双语" };
  const SOURCE_LABELS = { thunder: "迅雷字幕", shooter: "射手", assrt: "ASSRT" };
  const SOURCE_SHORT_LABELS = { thunder: "迅雷", shooter: "射手", assrt: "ASSRT" };
  const ASSRT_TOKEN_KEY = "litepan.subtitle-search.assrt-token";

  let messageSeq = 0;
  const pending = new Map();
  window.addEventListener("message", (event) => {
    const message = event.data;
    if (!message || message.type !== "litepan:reply" || typeof message.id !== "number") return;
    const entry = pending.get(message.id);
    if (!entry) return;
    pending.delete(message.id);
    if (message.ok) entry.resolve(message.data);
    else entry.reject(new Error(typeof message.error === "string" ? message.error : "请求失败"));
  });

  function postToHost(message) {
    if (window.parent === window) return Promise.reject(new Error("只能在 LitePan 字幕查找插件界面中运行"));
    const id = ++messageSeq;
    return new Promise((resolve, reject) => {
      pending.set(id, { resolve, reject });
      window.parent.postMessage({ ...message, id }, "*");
    });
  }

  function hostAPI(path, method = "GET", body) {
    const message = { type: "litepan:api", path, method };
    if (body !== undefined) message.body = body;
    return postToHost(message);
  }

  window.__subtitleHostAPI = hostAPI;

  function scheduleHeightReport() {
    if (window.parent === window) return;
    requestAnimationFrame(() => {
      const app = document.getElementById("app");
      const height = Math.ceil(app?.getBoundingClientRect().height || document.documentElement.scrollHeight || 0);
      if (height > 0) window.parent.postMessage({ type: "litepan:resize", height }, "*");
    });
  }

  function hostConfirm(options) {
    return postToHost({ type: "litepan:confirm", options }).catch(() => false);
  }

  function hostToast(kind, message) {
    window.parent.postMessage({ type: "litepan:toast", kind, message }, "*");
  }

  async function runTool(input) {
    const response = await postToHost({ type: "litepan:tool", tool: "ui", input });
    if (!response || response.ok !== true) {
      const message = response?.summary || response?.title || "插件工具执行失败";
      throw new Error(message);
    }
    return response.data;
  }

  function errorMessage(error, fallback = "操作失败") {
    return error instanceof Error && error.message ? error.message : fallback;
  }

  function toast(message, kind = "warning") {
    if (window.parent !== window) hostToast(kind, message);
    else {
      const element = $("#toast");
      element.textContent = message;
      element.classList.add("is-visible");
      clearTimeout(toast.timer);
      toast.timer = setTimeout(() => element.classList.remove("is-visible"), 2600);
    }
  }

  function fileExtension(name) {
    const index = String(name || "").lastIndexOf(".");
    return index >= 0 ? String(name).slice(index + 1).toLowerCase() : "";
  }

  function formatBytes(bytes) {
    const value = Number(bytes);
    if (!Number.isFinite(value) || value <= 0) return "";
    const units = ["B", "KB", "MB", "GB", "TB"];
    const index = Math.min(Math.floor(Math.log(value) / Math.log(1024)), units.length - 1);
    const number = value / 1024 ** index;
    return `${number >= 10 || index === 0 ? Math.round(number) : number.toFixed(1)} ${units[index]}`;
  }

  function formatDurationMS(ms) {
    if (!Number.isFinite(ms) || ms <= 0) return "—";
    const total = Math.round(ms / 1000);
    const hour = Math.floor(total / 3600);
    const minute = Math.floor((total % 3600) / 60);
    const second = total % 60;
    if (hour > 0) return `${hour}:${String(minute).padStart(2, "0")}:${String(second).padStart(2, "0")}`;
    return `${minute}:${String(second).padStart(2, "0")}`;
  }

  function deltaLabel(item) {
    if (!item.duration_ms || !state.mediaDurationMS) return "—";
    const difference = Math.round((item.duration_ms - state.mediaDurationMS) / 1000);
    if (Math.abs(difference) <= 1) return "时长一致";
    const absolute = Math.abs(difference);
    const hour = Math.floor(absolute / 3600);
    const minute = Math.floor((absolute % 3600) / 60);
    const second = absolute % 60;
    const text = hour > 0
      ? `${hour} 小时 ${minute} 分`
      : minute > 0 ? `${minute} 分 ${second} 秒` : `${second} 秒`;
    return `${difference > 0 ? "+" : "−"}${text}`;
  }

  function queryFromFields() {
    const title = $("#confirm-title").value.trim();
    const year = $("#confirm-year").value.trim();
    const season = $("#confirm-season").value.trim();
    const episode = $("#confirm-episode").value.trim();
    let query = title;
    if (season || episode) {
      if (season) query += ` S${String(Number(season) || 0).padStart(2, "0")}`;
      if (episode) query += `E${String(Number(episode) || 0).padStart(2, "0")}`;
    }
    if (year) query += ` ${year}`;
    return query.trim();
  }

  function updateKeywordPreview() {
    const query = queryFromFields();
    $("#confirm-keyword").textContent = query || "先填写片名";
  }

  const state = {
    screen: "start",
    accountId: null,
    selectedFile: null,
    inspecting: false,
    inspect: null,
    searchSeq: 0,
    searching: false,
    results: [],
    sourceStatuses: [],
    mediaDurationMS: 0,
    selectedResultId: "",
    previewCache: new Map(),
    previewLoading: new Set(),
    saveDraft: "",
    saving: false,
    saved: null,
    lastSearch: null,
    searchCompleted: false,
  };
  function pickerFolderLabel(accountName, path) {
    const segments = String(path || "/").split("/").map((part) => part.trim()).filter(Boolean);
    return [accountName, ...segments].filter(Boolean).join(" / ") || "已选目录";
  }

  function canGoToStep(index) {
    if (index === 0) return true;
    if (state.searching) return false;
    if (index === 1) return Boolean(state.selectedFile);
    if (index === 2) return state.searchCompleted;
    if (index === 3) return Boolean(state.saved);
    return false;
  }

  function updateStepNavigation() {
    $$(".step").forEach((element) => {
      element.disabled = !canGoToStep(Number(element.dataset.step));
      if (element.classList.contains("is-active")) element.setAttribute("aria-current", "step");
      else element.removeAttribute("aria-current");
    });
  }

  function goToStep(index) {
    if (index === 0) {
      showStartFresh();
      void openPicker();
      return;
    }
    if (state.searching) return;
    if (index === 1 && canGoToStep(1)) showScreen("confirm");
    else if (index === 2 && canGoToStep(2)) showScreen("results");
    else if (index === 3 && canGoToStep(3)) showScreen("success");
  }

  function showScreen(name) {
    state.screen = name;
    ["start", "confirm", "searching", "results", "success"].forEach((screen) => {
      $("#screen-" + screen).classList.toggle("is-active", screen === name);
    });
    const step = { start: -1, confirm: 1, searching: 2, results: 2, success: 3 }[name];
    $("#flowbar").classList.toggle("is-hidden", step < 0);
    $$(".step").forEach((element, index) => {
      element.classList.toggle("is-active", index === step);
      element.classList.toggle("is-done", index < step);
    });
    updateStepNavigation();
    scheduleHeightReport();
    window.scrollTo(0, 0);
  }

  async function openPicker() {
    if (state.inspecting) return;
    try {
      const picked = await postToHost({
        type: "litepan:pick-file",
        accountId: state.accountId,
        initialPath: state.selectedFile?.path || "",
      });
      if (!picked) return;
      state.accountId = picked.accountId;
      state.selectedFile = {
        accountId: picked.accountId,
        parentId: picked.parentId,
        path: picked.path || "/",
        folderLabel: pickerFolderLabel(picked.accountName, picked.path),
        item: picked.file,
      };
      resetSearchState();
      await inspectSelected();
    } catch (error) {
      toast(errorMessage(error, "打开视频选择器失败"), "error");
    }
  }

  async function inspectSelected() {
    if (!state.selectedFile || state.inspecting) return;
    state.inspecting = true;
    const startButton = $("#start-btn");
    const originalLabel = startButton.innerHTML;
    startButton.disabled = true;
    startButton.textContent = "正在读取视频信息…";
    try {
      const data = await runTool({
        action: "inspect",
        account_id: state.selectedFile.accountId,
        file_id: state.selectedFile.item.id,
      });
      if (!data || !data.file) throw new Error("没有拿到文件信息");
      state.inspect = data;
      state.selectedFile.item = { ...state.selectedFile.item, ...data.file };
      openConfirm(data);
    } catch (error) {
      toast(errorMessage(error, "解析视频信息失败"), "error");
    } finally {
      state.inspecting = false;
      startButton.disabled = false;
      startButton.innerHTML = originalLabel;
    }
  }

  function openConfirm(data) {
    const file = data.file || {};
    const hints = data.hints || {};
    $("#confirm-file-name").textContent = file.name || state.selectedFile.item.name;
    $("#confirm-file-path").textContent = `${state.selectedFile.folderLabel || "—"} · ${formatBytes(file.size) || "大小未知"}`;
    $("#confirm-file-kind").textContent = (fileExtension(file.name) || "视频").toUpperCase();
    $("#confirm-title").value = hints.title || "";
    $("#confirm-year").value = hints.year || "";
    $("#confirm-season").value = hints.season || "";
    $("#confirm-episode").value = hints.episode || "";
    $("#meta-source").textContent = "来自文件名";
    renderMedia(data.media || {});
    updateKeywordPreview();
    showScreen("confirm");
  }

  function renderMedia(media) {
    const duration = $("#media-duration");
    const resolution = $("#media-resolution");
    const bitrate = $("#media-bitrate");
    const codec = $("#media-codec");
    const note = $("#media-note");
    if (media.available) {
      duration.textContent = formatDurationMS(media.duration_ms);
      resolution.textContent = media.width && media.height ? `${media.width} × ${media.height}` : "—";
      bitrate.textContent = media.bitrate_kbps ? `${media.bitrate_kbps} kb/s` : "—";
      codec.textContent = (media.video_codec || "—").toUpperCase();
      note.textContent = "";
      note.hidden = true;
      note.classList.remove("is-warning");
    } else {
      duration.textContent = "未获取";
      resolution.textContent = "—";
      bitrate.textContent = "—";
      codec.textContent = "—";
      note.hidden = false;
      note.textContent = media.error || "未获取到媒体信息，将使用文件名匹配。";
      note.classList.add("is-warning");
    }
  }

  function assrtToken() {
    return ($("#assrt-token-input")?.value || "").trim();
  }

  function syncAssrtTokenField() {
    const field = $("#assrt-token-field");
    const checkbox = $('input[name="source"][value="assrt"]');
    if (field) field.hidden = !checkbox?.checked;
  }

  function setupAssrtToken() {
    const input = $("#assrt-token-input");
    const checkbox = $('input[name="source"][value="assrt"]');
    if (!input || !checkbox) return;
    try { input.value = localStorage.getItem(ASSRT_TOKEN_KEY) || ""; } catch {}
    input.addEventListener("input", () => {
      try {
        if (input.value.trim()) localStorage.setItem(ASSRT_TOKEN_KEY, input.value.trim());
        else localStorage.removeItem(ASSRT_TOKEN_KEY);
      } catch {}
    });
    checkbox.addEventListener("change", syncAssrtTokenField);
    syncAssrtTokenField();
  }

  function selectedSources() {
    return $$('input[name="source"]:checked').map((input) => input.value);
  }

  function languageLabel(key) {
    return LANGUAGE_LABELS[key] || key;
  }

  function renderSearching(sources, query) {
    $("#searching-query").textContent = `「${query}」· ${languageLabel($("#language-select").value)}`;
    $("#searching-sources").innerHTML = sources.map((source) => `
      <div class="search-source">
        <span class="source-dot" aria-hidden="true"></span>
        <span>${escapeHTML(SOURCE_LABELS[source] || source)}</span>
        <small>查询中…</small>
      </div>`).join("");
  }

  function showSearching(sources, query) {
    renderSearching(sources, query);
    showScreen("searching");
  }

  async function startSearch() {
    if (state.searching) return;
    const title = $("#confirm-title").value.trim();
    if (!title) {
      toast("请先填写片名");
      $("#confirm-title").focus();
      return;
    }
    const sources = selectedSources();
    if (!sources.length) {
      toast("至少选择一个字幕来源");
      return;
    }
    if (sources.includes("assrt") && !assrtToken()) {
      toast("请填写 ASSRT Token");
      $("#assrt-token-input")?.focus();
      return;
    }
    const season = $("#confirm-season").value.trim();
    const episode = $("#confirm-episode").value.trim();
    if ((season && !/^\d+$/.test(season)) || (episode && !/^\d+$/.test(episode))) {
      toast("季 / 集需要填写数字");
      return;
    }
    const language = $("#language-select").value;
    const query = queryFromFields();
    const run = ++state.searchSeq;
    state.searching = true;
    state.searchCompleted = false;
    state.saved = null;
    const searchButton = $("#search-btn");
    searchButton.disabled = true;
    searchButton.textContent = "搜索中…";
    state.lastSearch = { title, year: $("#confirm-year").value.trim(), season, episode, sources, language, query };
    showSearching(sources, query);
    try {
      const data = await runTool({
        action: "search",
        account_id: state.selectedFile.accountId,
        file_id: state.selectedFile.item.id,
        title,
        year: state.lastSearch.year,
        season,
        episode,
        language,
        sources,
        assrt_token: sources.includes("assrt") ? assrtToken() : "",
        duration_ms: state.inspect?.media?.available ? state.inspect.media.duration_ms || 0 : 0,
      });
      if (run !== state.searchSeq) return;
      state.results = Array.isArray(data?.results) ? data.results : [];
      state.sourceStatuses = Array.isArray(data?.sources) ? data.sources : [];
      state.mediaDurationMS = Number(data?.media_duration_ms) || 0;
      state.selectedResultId = state.results[0]?.id || "";
      state.previewCache = new Map();
      state.previewLoading = new Set();
      state.saveDraft = "";
      state.searchCompleted = true;
      renderResults();
      showScreen("results");
    } catch (error) {
      if (run !== state.searchSeq) return;
      toast(errorMessage(error, "搜索字幕失败"), "error");
      showScreen("confirm");
    } finally {
      if (run === state.searchSeq) {
        state.searching = false;
        searchButton.disabled = false;
        searchButton.textContent = "搜索字幕 →";
        updateStepNavigation();
      }
    }
  }

  function candidateMeta(item) {
    const parts = [item.duration_ms ? formatDurationMS(item.duration_ms) : "时长未知"];
    if (item.duration_ms && state.mediaDurationMS) parts.push(deltaLabel(item));
    parts.push(item.match);
    return parts.join(" · ");
  }

  function sourceStatusHTML() {
    return state.sourceStatuses
      .filter((source) => !(source.status === "ok" && source.count > 0 && !source.message))
      .map((source) => {
        const label = source.label || SOURCE_LABELS[source.key] || source.key;
        const message = source.message || "";
        const tone = source.status === "ok" && source.count > 0 ? "is-ok" :
          source.status === "error" ? "is-error" : "is-warn";
        const count = source.count ? ` ${source.count} 条` : "";
        const note = source.status === "ok" && source.count > 0 ? source.message : message;
        const text = `${label}${count}${note ? `：${note}` : ""}`;
        return `<span class="source-status ${tone}" title="${escapeHTML(text)}"><strong>${escapeHTML(label)}</strong>${count}${note ? `：${escapeHTML(note)}` : ""}</span>`;
      }).join("");
  }

  function resultSummaryHTML(search) {
    const sourceCounts = state.sourceStatuses
      .filter((source) => source.count > 0)
      .map((source) => `${escapeHTML(source.label || SOURCE_LABELS[source.key] || source.key)} ${source.count} 条`);
    const total = state.sourceStatuses.reduce((sum, source) => sum + (source.count || 0), 0);
    let stats = escapeHTML(languageLabel(search.language || "all"));
    if (sourceCounts.length) {
      stats += ` · ${sourceCounts.join(" · ")}`;
      if (total > state.results.length) stats += ` · 按匹配度显示前 ${state.results.length} 条`;
    } else {
      stats += " · 0 条候选";
    }
    const name = state.selectedFile.item.name || "";
    return `
      <span class="query-video" title="${escapeHTML(name)}">${escapeHTML(name)}</span>
      <span>搜索词：<b>${escapeHTML(search.query || "")}</b></span>
      <span>${stats}</span>`;
  }

  function renderResults() {
    const search = state.lastSearch || {};
    $("#query-summary").innerHTML = resultSummaryHTML(search);
    const statuses = $("#source-statuses");
    statuses.innerHTML = sourceStatusHTML();
    statuses.hidden = !statuses.innerHTML;
    if (!state.results.length) {
      $("#result-list").innerHTML = `<div class="candidate-empty">
        <strong>没有符合条件的字幕</strong>
        可以修改搜索词、换一个语言，或者把来源都选上再试一次。
        <div class="empty-actions">
          <button class="btn btn-secondary btn-sm" type="button" data-empty="edit">修改搜索</button>
          ${search.language && search.language !== "all" ? `<button class="btn btn-soft btn-sm" type="button" data-empty="loosen">全部语言重试</button>` : ""}
        </div>
      </div>`;
      $("#result-detail").innerHTML = "";
      return;
    }
    $("#result-list").innerHTML = state.results.map((item) => {
      const selected = item.id === state.selectedResultId;
      const scoreClass = item.score >= 80 ? "" : item.score >= 60 ? " score-medium" : " score-low";
      const tag = item.hash_match ? `<span class="tag-hash">${item.source === "shooter" ? "哈希命中" : "CID 命中"}</span>` : "";
      return `<button class="candidate${selected ? " is-selected" : ""}" type="button" data-result="${escapeHTML(item.id)}" aria-pressed="${selected}">
        <span class="candidate-check" aria-hidden="true"></span>
        <span class="candidate-main">
          <span class="candidate-tags"><span class="source-badge source-${escapeHTML(item.source)}">${escapeHTML(SOURCE_SHORT_LABELS[item.source] || item.source)}</span>
            <span class="tag-muted">${escapeHTML(item.language)}</span><span class="tag-muted">${escapeHTML(item.format)}</span>${tag}</span>
          <span class="candidate-title">${escapeHTML(item.release)}</span>
          <span class="candidate-meta">${escapeHTML(candidateMeta(item))}</span>
        </span>
        <span class="candidate-score${scoreClass}"><b>${item.score || "—"}</b><small>匹配分</small></span>
      </button>`;
    }).join("");
    renderDetail();
  }

  function chooseResult(id) {
    if (state.selectedResultId === id) return;
    state.selectedResultId = id;
    state.saveDraft = "";
    const list = $("#result-list");
    const scrollTop = list.scrollTop;
    renderResults();
    list.scrollTop = scrollTop;
  }

  function previewHTML(item) {
    const cached = state.previewCache.get(item.id);
    if (!cached) {
      return `<div class="preview-loading"><span class="picker-spinner" aria-hidden="true"></span>正在读取字幕预览…</div>`;
    }
    if (cached.error) {
      return `<div class="detail-warning">预览读取失败：${escapeHTML(cached.error)}</div>`;
    }
    const data = cached.data || {};
    const lines = Array.isArray(data.lines) ? data.lines : [];
    let html = "";
    if (data.warning) html += `<div class="detail-warning">${escapeHTML(data.warning)}</div>`;
    if (lines.length) {
      html += `<div class="preview-box">${lines.map((line) => `<div class="preview-line"><span class="preview-time">${escapeHTML(line.time)}</span><span class="preview-text">${escapeHTML(line.text)}</span></div>`).join("")}</div>`;
    } else if (!data.warning) {
      html += `<div class="preview-loading">没有可预览的文本</div>`;
    }
    const meta = [data.encoding, data.line_count ? `${data.line_count} 条字幕` : ""].filter(Boolean).join(" · ");
    if (meta) html += `<p class="preview-footnote">${escapeHTML(meta)}</p>`;
    return html;
  }

  function renderDetail() {
    const item = state.results.find((entry) => entry.id === state.selectedResultId);
    if (!item) {
      $("#result-detail").innerHTML = "";
      return;
    }
    const saveName = state.saveDraft || item.save_name || "";
    const cachedPreview = state.previewCache.get(item.id);
    $("#result-detail").innerHTML = `
      ${item.warning ? `<p class="detail-warning">${escapeHTML(item.warning)}</p>` : ""}
      <div class="preview-label"><span>字幕预览</span><small>只显示前 3 句</small></div>
      ${previewHTML(item)}
      <div class="save-form">
        <label for="save-name-input">保存文件名</label>
        <input id="save-name-input" type="text" value="${escapeHTML(saveName)}" spellcheck="false">
        <p class="save-dest">保存到 <span>${escapeHTML(state.selectedFile.folderLabel || "—")}</span> · 同名文件先提示</p>
        <div class="save-btn-row">
          <button class="btn btn-primary" id="save-subtitle-btn" type="button" ${state.saving ? "disabled" : ""}>${state.saving ? "保存中…" : "保存字幕"}</button>
        </div>
      </div>`;
    if (!cachedPreview && !state.previewLoading.has(item.id)) requestPreview(item);
  }

  async function requestPreview(item) {
    if (state.previewLoading.has(item.id)) return;
    state.previewLoading.add(item.id);
    try {
      const data = await runTool({ action: "preview", source: item.source, url: item.url, assrt_token: item.source === "assrt" ? assrtToken() : "" });
      state.previewCache.set(item.id, { data: data || {} });
    } catch (error) {
      state.previewCache.set(item.id, { error: errorMessage(error, "读取字幕预览失败") });
    } finally {
      state.previewLoading.delete(item.id);
      if (state.screen === "results" && state.selectedResultId === item.id) renderDetail();
    }
  }

  function syncSaveDraft() {
    const input = $("#save-name-input");
    if (input) state.saveDraft = input.value;
  }

  async function saveSubtitle() {
    if (state.saving) return;
    const item = state.results.find((entry) => entry.id === state.selectedResultId);
    if (!item) {
      toast("请选择一条字幕");
      return;
    }
    syncSaveDraft();
    const filename = (state.saveDraft || item.save_name || "").trim();
    if (!filename) {
      toast("请填写保存文件名");
      $("#save-name-input")?.focus();
      return;
    }
    state.saving = true;
    const button = $("#save-subtitle-btn");
    if (button) { button.disabled = true; button.textContent = "保存中…"; }
    try {
      let data = await runTool({
        action: "save",
        account_id: state.selectedFile.accountId,
        parent_id: state.selectedFile.parentId,
        filename,
        source: item.source,
        url: item.url,
        assrt_token: item.source === "assrt" ? assrtToken() : "",
        overwrite: false,
      });
      if (data?.conflict) {
        if (button) { button.disabled = false; button.textContent = "保存字幕"; }
        const accepted = await hostConfirm({
          title: "同名文件已存在",
          message: `目录里已经有 ${filename}。覆盖后，原来的字幕文件会被替换。`,
          confirmText: "覆盖",
          cancelText: "取消",
          danger: true,
        });
        if (!accepted) return;
        state.saving = true;
        if (button) { button.disabled = true; button.textContent = "保存中…"; }
        data = await runTool({
          action: "save",
          account_id: state.selectedFile.accountId,
          parent_id: state.selectedFile.parentId,
          filename,
          source: item.source,
          url: item.url,
          assrt_token: item.source === "assrt" ? assrtToken() : "",
          overwrite: true,
        });
      }
      if (data?.conflict) throw new Error("同名文件仍然存在");
      state.saved = { ...data, filename, item };
      showSuccess();
    } catch (error) {
      toast(errorMessage(error, "保存字幕失败"), "error");
      if (button) { button.disabled = false; button.textContent = "保存字幕"; }
    } finally {
      state.saving = false;
    }
  }

  function showSuccess() {
    const saved = state.saved;
    if (!saved) return;
    const fileName = saved.filename || saved.item?.save_name || "";
    $("#success-path").textContent = state.selectedFile.folderLabel || "—";
    $("#success-video-name").textContent = state.selectedFile.item.name;
    $("#success-sub-name").textContent = fileName;
    const sourceLabel = SOURCE_LABELS[saved.item?.source] || "字幕";
    const details = ["来源：" + sourceLabel];
    if (saved.item?.match) details.push("匹配方式：" + saved.item.match);
    if (saved.size) details.push(formatBytes(saved.size));
    $("#success-meta").textContent = details.join(" · ");
    showScreen("success");
  }

  function resetSearchState() {
    state.searchSeq += 1;
    state.searching = false;
    state.results = [];
    state.sourceStatuses = [];
    state.selectedResultId = "";
    state.previewCache = new Map();
    state.previewLoading = new Set();
    state.saveDraft = "";
    state.saving = false;
    state.saved = null;
    state.lastSearch = null;
    state.searchCompleted = false;
    const searchButton = $("#search-btn");
    if (searchButton) { searchButton.disabled = false; searchButton.textContent = "搜索字幕 →"; }
  }

  function showStartFresh() {
    resetSearchState();
    state.inspect = null;
    state.selectedFile = null;
    $$('input[name="source"]').forEach((input) => { input.checked = input.value === "thunder"; });
    syncAssrtTokenField();
    $("#language-select").value = "all";
    showScreen("start");
  }

  async function resetForAnother() {
    resetSearchState();
    state.inspect = null;
    state.selectedFile = null;
    await openPicker();
  }

  $("#start-btn").addEventListener("click", openPicker);
  $("#steps").addEventListener("click", (event) => {
    const step = event.target.closest(".step");
    if (!step || step.disabled) return;
    goToStep(Number(step.dataset.step));
  });
  ["confirm-title", "confirm-year", "confirm-season", "confirm-episode"].forEach((id) => {
    $("#" + id).addEventListener("input", updateKeywordPreview);
  });
  $("#search-btn").addEventListener("click", startSearch);
  $("#search-cancel").addEventListener("click", () => {
    state.searchSeq += 1;
    state.searching = false;
    const searchButton = $("#search-btn");
    searchButton.disabled = false;
    searchButton.textContent = "搜索字幕 →";
    showScreen("confirm");
  });
  $("#result-list").addEventListener("click", (event) => {
    const candidate = event.target.closest("[data-result]");
    if (candidate) { chooseResult(candidate.dataset.result); return; }
    const action = event.target.closest("[data-empty]");
    if (!action) return;
    if (action.dataset.empty === "edit") {
      showScreen("confirm");
    } else if (action.dataset.empty === "loosen") {
      $("#language-select").value = "all";
      state.searchSeq += 1;
      state.searching = false;
      void startSearch();
    }
  });
  $("#result-detail").addEventListener("input", (event) => {
    if (event.target.id === "save-name-input") syncSaveDraft();
  });
  $("#result-detail").addEventListener("click", (event) => {
    if (event.target.closest("#save-subtitle-btn")) void saveSubtitle();
  });
  $("#again-btn").addEventListener("click", () => { void resetForAnother(); });
  $("#done-btn").addEventListener("click", showStartFresh);

  // 初始化：不自动访问外部网站，等用户明确点击。
  if (window.parent !== window) {
    const app = document.getElementById("app");
    if (app) new ResizeObserver(scheduleHeightReport).observe(app);
  }
  setupAssrtToken();
  showScreen("start");
  scheduleHeightReport();
})();
