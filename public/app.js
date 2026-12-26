const $ = (id) => document.getElementById(id);

const params = new URLSearchParams(location.search);
let TOKEN = params.get("t") || sessionStorage.getItem("lingyange-token") || "";
if (params.get("t")) sessionStorage.setItem("lingyange-token", params.get("t"));
if (TOKEN && window.history.replaceState) {
  window.history.replaceState(null, "", location.pathname);
}

const GROUP_SIZE = 24;
const LOG_LIMIT = 200;

const state = {
  view: null,
  selected: new Set(),
  selectionInitialized: false,
  tab: "play",
  boardOpen: true,
  collapsedGroups: new Set(),
  logPaused: false,
  pausedLog: null,
  clearedLogKeys: new Set(),
};

function wipeSecrets() {
  for (const id of ["pw", "derivePassword", "importSecret", "importPassword"]) {
    const el = $(id);
    if (el) el.value = "";
  }
}

async function api(path, body) {
  const r = await fetch(path, {
    method: body === undefined ? "GET" : "POST",
    headers: { "Content-Type": "application/json", "X-Token": TOKEN },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const j = await r.json().catch(() => ({}));
  if (!r.ok) throw new Error(j.error || `HTTP ${r.status}`);
  return j;
}

const short = (a) => (a ? `${a.slice(0, 6)}…${a.slice(-4)}` : "—");
const esc = (t) =>
  String(t ?? "").replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));

function selectedList() {
  return Array.from(state.selected);
}

function rangeValue() {
  return ($("seatRange") && $("seatRange").value.trim()) || "";
}

function actionPayload(extra) {
  const range = rangeValue();
  const body = Object.assign({}, extra || {});
  if (range) body.range = range;
  else body.who = selectedList();
  return body;
}

function autoGasPayload() {
  return {
    autoFundGas: $("autoFundGas").checked,
    autoGasTargetDAI: $("autoGasTarget").value.trim() || "0.2",
  };
}

function autoGasNote() {
  if (!$("autoFundGas").checked) return "未开启自动补 Gas：队员 DAI 不够时会直接失败。";
  return `已开启自动补 Gas：队员 DAI 低于本笔所需时，主号会先补到 ${$("autoGasTarget").value.trim() || "0.2"} DAI，并保留至少 1 DAI。`;
}

function entryModeLabel() {
  const sel = $("entryMode");
  return sel && sel.selectedOptions[0] ? sel.selectedOptions[0].textContent : "能打就打 · 可执行账号先入场";
}

function previewSummaryText(summary) {
  if (!summary) return "";
  return `入场方式：${summary.entryModeLabel || entryModeLabel()}。可立即执行 ${summary.ready ?? "—"} 个，跳过 ${summary.skipped ?? "—"} 个。预计第一轮补 Gas ${summary.topUpGas || "0"} DAI，补 FT ${summary.topUpFT || "0"}。`;
}

function autoFundFTNote() {
  if (!$("autoFundFT").checked) return "未开启自动补 FT：小号钱包 FT 不够入场费时会直接失败。";
  return "已开启自动补 FT：小号钱包 FT 不够本局入场费时，主号会先补足差额。内部奖励已够 90 FT 时不补。";
}

function selectedAccountCount() {
  const range = rangeValue();
  if (range) {
    try {
      return parseRange(range).length;
    } catch (err) {
      return selectedList().length;
    }
  }
  return selectedList().length;
}

function playConfirmText() {
  const autoFT = $("autoFundFT").checked ? "开启" : "关闭";
  const autoGas = $("autoFundGas").checked ? "开启" : "关闭";
  return [
    `已选账号数：${selectedAccountCount()}`,
    `局数设置：${roundsNote()}`,
    `Gas 下限：${$("gasFloor").value}`,
    `自动补 FT：${autoFT}`,
    `自动补 Gas：${autoGas}`,
    "如需提前估算补币，可点旁边的「预演 Dry-Run」。",
  ].join("\n");
}

function renderBatchFund(info) {
  const status = $("batchFundStatus");
  const input = $("batchFundAddr");
  if (!status) return;
  if (info && info.enabled && info.contract) {
    status.textContent = info.hint || `已启用一笔补币：${info.contract}`;
    if (input && document.activeElement !== input && !input.value) input.value = info.contract;
  } else {
    status.textContent = (info && info.hint) || "未配置批量补币合约，当前为逐笔转账。";
  }
}

function sumField(rows, key) {
  return rows.reduce((sum, row) => {
    const n = Number(row[key]);
    return sum + (Number.isFinite(n) ? n : 0);
  }, 0);
}

const SECT_NAMES = [
  "长孙无忌", "杜如晦", "魏征", "房玄龄", "高士廉", "萧瑀",
  "虞世南", "刘政会", "唐俭", "张公谨", "李靖", "李勣",
  "李孝恭", "尉迟敬德", "段志玄", "刘弘基", "屈突通", "殷开山",
  "柴绍", "长孙顺德", "张亮", "侯君集", "程知节", "秦琼",
];

function sectCell(row) {
  if (!row.master) return "—";
  const id = Number(row.heroId);
  if (!Number.isInteger(id) || id < 0 || id > 23) return row.heroId || "—";
  const name = row.heroName || SECT_NAMES[id];
  return `${id} · ${name}`;
}

function sectChoice() {
  const value = $("sectChoice").value;
  if (value === "random" || value === "round_robin") {
    return { sectMode: value, label: $("sectChoice").selectedOptions[0].textContent };
  }
  const id = Number(value);
  return { sectMode: "fixed", heroId: id, label: $("sectChoice").selectedOptions[0].textContent };
}

function currentRows() {
  const v = state.view;
  if (!v) return [];
  if (v.rows && v.rows.length) return v.rows;
  return (v.seats || []).map((s) => ({
    index: s.index, kind: s.kind, label: s.label, address: s.address,
    dai: "—", ft: "—", internal: "—", stamina: "—", inQueue: false, master: "", heroId: "—", cobuildable: "—", referral: "—", stipend: "—", bannerReward: "—", courtStipend: "—",
  }));
}

function seatGroups(rows) {
  const buckets = new Map();
  rows.forEach((row, pos) => {
    const idx = Number.isInteger(Number(row.index)) ? Number(row.index) : pos;
    const group = Math.floor(Math.max(0, idx) / GROUP_SIZE) + 1;
    if (!buckets.has(group)) buckets.set(group, []);
    buckets.get(group).push(row);
  });
  return Array.from(buckets.keys()).sort((a, b) => a - b).map((n) => ({ n, rows: buckets.get(n) }));
}

function groupSelectedCount(group) {
  return group.rows.filter((row) => state.selected.has(row.address)).length;
}

function logKey(line) {
  return `${line.at || ""}|${line.kind || ""}|${line.text || ""}`;
}

function visibleLogs(lines) {
  return (lines || []).filter((line) => !state.clearedLogKeys.has(logKey(line))).slice(0, LOG_LIMIT);
}

function updateBoardChrome(rows) {
  const groups = seatGroups(rows);
  const selected = selectedList().length;
  $("pickInfo").textContent = `已选 ${selected} / ${rows.length}`;
  $("btnToggleBoard").textContent = state.boardOpen
    ? "收起账号列表 ▴"
    : `展开账号列表（共 ${rows.length} 个 · 已选 ${selected} 个）▾`;
  $("boardBody").hidden = !state.boardOpen;
  const bannerTotal = sumField(rows, "banners");
  const newTotal = sumField(rows, "newBanners");
  if ($("boardTotals")) $("boardTotals").textContent = `全部账号 · 帅旗 ${bannerTotal} · 新增 ${newTotal}`;
  $("groupPills").innerHTML = groups.map((group) => {
    const count = groupSelectedCount(group);
    const on = group.rows.length && count === group.rows.length ? " on" : "";
    return `<button type="button" class="pill${on}" data-group-pick="${group.n}">选第 ${group.n} 组</button>`;
  }).join("");
  groups.forEach((group) => {
    const label = document.querySelector(`[data-group-label="${group.n}"]`);
    if (label) label.textContent = `第 ${group.n} 组 · 已选 ${groupSelectedCount(group)} / ${group.rows.length} 个账号`;
  });
}

function accountRow(row) {
  const checked = state.selected.has(row.address) ? "checked" : "";
  return `<tr>
      <td><input type="checkbox" data-addr="${esc(row.address)}" ${checked} /></td>
      <td>[${String(row.index ?? "").padStart(2, "0")}] ${esc(row.label || "")} · ${esc(row.kind === "master" ? "主号" : "队员")}<br /><span class="dim">${esc(short(row.address))}</span></td>
      <td>${esc(row.dai || "—")}</td>
      <td>${esc(row.ft || "—")}</td>
      <td>${esc(row.internal || "—")}</td>
      <td>${esc(row.status || "—")}</td>
      <td>${esc(row.rounds || "—")}</td>
      <td>${esc(row.banners || "—")}</td>
      <td>${esc(row.newBanners || "—")}</td>
      <td>${esc(row.stamina || "—")}</td>
      <td>${row.inQueue ? "是" : "否"}</td>
      <td>${esc(row.master ? short(row.master) : "未拜师")}</td>
      <td>${esc(sectCell(row))}</td>
      <td>${esc(row.cobuildable || "—")}</td>
      <td>${esc(row.referral || "—")}</td>
      <td>${esc(row.stipend || "—")}</td>
      <td>${esc(row.bannerReward || "—")}</td>
      <td>${esc(row.courtStipend || "—")}</td>
    </tr>`;
}

function renderBoard(rows) {
  const groups = seatGroups(rows);
  updateBoardChrome(rows);
  if (!rows.length) {
    $("boardBody").innerHTML = `<p class="dim">还没有账号。可解锁已有 keys.json，或在设置里导入。</p>`;
    return;
  }
  $("boardBody").innerHTML = groups.map((group) => {
    const collapsed = state.collapsedGroups.has(group.n);
    const body = collapsed ? "" : `<div class="table-wrap"><table>
      <thead><tr>
        <th></th><th>账号</th><th>DAI</th><th>FT</th><th>内部奖励</th><th>状态</th><th>场次</th><th>帅旗 ${sumField(group.rows, "banners")}</th><th>新增 ${sumField(group.rows, "newBanners")}</th><th>体力</th><th>排队</th><th>师父</th><th>门派</th><th>共建可领</th><th>推荐可领</th><th>活跃津贴</th><th>帅旗日赏</th><th>御赐封赏</th>
      </tr></thead>
      <tbody>${group.rows.map(accountRow).join("")}</tbody>
    </table></div>`;
    return `<div class="seat-group" data-group="${group.n}">
      <div class="group-bar" data-group-toggle="${group.n}">
        <button type="button" class="group-toggle" data-group-toggle="${group.n}" aria-expanded="${collapsed ? "false" : "true"}">${collapsed ? "▾ 展开" : "▴ 收起"}</button>
        <div class="group-label" data-group-label="${group.n}">第 ${group.n} 组 · 已选 ${groupSelectedCount(group)} / ${group.rows.length} 个账号</div>
        <button type="button" data-group-select="${group.n}">选本组</button>
        <button type="button" data-group-clear="${group.n}">取消本组</button>
      </div>
      ${body}
    </div>`;
  }).join("");
}

function renderLog(view) {
  const source = state.logPaused ? (state.pausedLog || []) : (view.log || []);
  const lines = visibleLogs(source);
  const chronological = lines.slice().reverse();
  const logEl = $("log");
  const prevTop = logEl.scrollTop;
  logEl.innerHTML = chronological.map((line) => `<div class="${esc(line.kind || "")}">${esc(line.at)} ${esc(line.text)}</div>`).join("")
    || `<div class="dim">还没有日志。</div>`;
  $("logFoot").textContent = `${lines.length} 条记录 · 最近 ${LOG_LIMIT} 条`;
  const running = !!(view.busy || (view.play && view.play.running));
  if (state.logPaused) $("logStatus").textContent = "已暂停显示";
  else if (running) $("logStatus").textContent = `进行中 · ${view.busy || "开打中"}`;
  else $("logStatus").textContent = "就绪 · 等待操作";
  $("btnLogPause").textContent = state.logPaused ? "继续显示" : "暂停显示";
  if ($("logFollow").checked && !state.logPaused) logEl.scrollTop = logEl.scrollHeight;
  else logEl.scrollTop = prevTop;
}

function setGroupSelection(groupNo, selected) {
  const group = seatGroups(currentRows()).find((item) => item.n === groupNo);
  if (!group) return;
  group.rows.forEach((row) => {
    if (selected) state.selected.add(row.address);
    else state.selected.delete(row.address);
  });
  render();
}

function roundsValue() {
  if ($("rounds").value === "custom") return Number($("roundsCustom").value);
  return Number($("rounds").value);
}

function roundsNote() {
  const n = roundsValue();
  if (!Number.isFinite(n) || n <= 0) return "每号打满链上剩余体力";
  return `每号最多 ${n} 局`;
}

function parseRange(spec) {
  const cleaned = spec.replace(/\s+/g, "");
  if (!cleaned) throw new Error("席位范围是空的");
  const out = [];
  const seen = new Set();
  for (const part of cleaned.split(",")) {
    if (!part) throw new Error("席位范围不合法");
    let from = part;
    let to = part;
    if (part.includes("-")) {
      const bits = part.split("-");
      if (bits.length !== 2 || !bits[0] || !bits[1]) throw new Error("席位范围不合法");
      from = bits[0];
      to = bits[1];
    }
    let a = Number(from);
    let b = Number(to);
    if (!Number.isInteger(a) || !Number.isInteger(b) || a < 0 || b < 0) throw new Error("席位范围不合法");
    if (a > b) [a, b] = [b, a];
    for (let i = a; i <= b; i += 1) {
      if (!seen.has(i)) {
        seen.add(i);
        out.push(i);
      }
    }
  }
  return out;
}

function confirmAction(title, body) {
  return new Promise((resolve) => {
    $("modalTitle").textContent = title;
    $("modalBody").textContent = body;
    $("modal").hidden = false;
    const done = (ok) => {
      $("modal").hidden = true;
      $("modalOk").onclick = null;
      $("modalCancel").onclick = null;
      resolve(ok);
    };
    $("modalOk").onclick = () => done(true);
    $("modalCancel").onclick = () => done(false);
  });
}

function setTab(name) {
  state.tab = name;
  $("tab-play").hidden = name !== "play";
  $("tab-setup").hidden = name !== "setup";
  document.querySelectorAll(".tab").forEach((btn) => {
    btn.classList.toggle("on", btn.dataset.tab === name);
  });
}

function render() {
  const v = state.view;
  if (!v) return;
  $("lockState").textContent = v.locked ? "锁着" : "已解锁";
  $("appVersion").textContent = v.version ? `版本 ${v.version}` : "版本 —";
  $("block").textContent = v.overview && v.overview.block ? `区块 ${v.overview.block}` : "—";
  const running = !!(v.busy || (v.play && v.play.running));
  $("busy").hidden = !running;
  $("busy").textContent = v.busy || (v.play && v.play.running ? "开打中" : "—");
  $("btnStop").hidden = !running;

  const ov = v.overview || {};
  const totals = v.totals || {};
  $("statMasterDAI").textContent = totals.masterDAI || "—";
  $("statMembersDAI").textContent = totals.membersDAI || "—";
  $("statAllDAI").textContent = totals.allDAI || "—";
  $("statMasterFT").textContent = totals.masterFT || "—";
  $("statMembersFT").textContent = totals.membersFT || "—";
  $("statAllInternal").textContent = totals.allInternal || "—";
  $("statRounds").textContent = `${totals.played ?? "—"} / ${totals.target ?? "—"}`;
  $("statReady").textContent = `${totals.bound ?? "—"} / ${totals.approved ?? "—"}`;
  $("entryFee").textContent = `${ov.entryFee || "90"} FT`;
  $("activityCap").textContent = ov.activityCap || "—";
  $("waiting").textContent = ov.waiting || "—";
  $("currentGame").textContent = ov.currentGame || "—";
  $("rpcError").hidden = !ov.rpcError;
  $("rpcError").textContent = ov.rpcError || "";
  renderBatchFund(v.batchFund);

  const rows = currentRows();
  if (!state.selectionInitialized && rows.length) {
    rows.forEach((r) => state.selected.add(r.address));
    state.selectionInitialized = true;
  }
  renderBoard(rows);

  const sources = v.mnemonicSources || [];
  $("deriveSource").innerHTML = sources.map((s) => `<option value="${esc(s.id)}">${esc(s.label)} · 下一号 ${s.nextIndex || 1}</option>`).join("")
    || `<option value="">解锁后显示可派生的助记词组</option>`;

  $("seatList").innerHTML = (v.seats || []).map((s) => `<div class="seat">
      <strong>[${String(s.index).padStart(2, "0")}] ${esc(s.label)}</strong>
      <span>${esc(s.kind === "master" ? "主号" : "队员")}</span>
      <span class="dim">${esc(s.source || "")}</span>
      <span class="dim">${esc(s.address)}</span>
      <button data-rename="${esc(s.address)}">改名</button>
      <button data-remove="${esc(s.address)}">删除</button>
    </div>`).join("") || `<p class="dim">还没有本地账号。</p>`;

  renderLog(v);
}

async function refreshState() {
  state.view = await api("/api/state");
  render();
}

async function refreshChain() {
  state.view = await api("/api/refresh", {});
  render();
}

function selectionNote() {
  const range = rangeValue();
  if (range) return `席位范围：${range}`;
  const who = selectedList();
  return `账号数：${who.length}\n${who.map(short).join("\n")}`;
}

async function withConfirm(title, detail, fn) {
  if (state.view && state.view.locked) {
    alert("请先解锁密钥文件");
    return;
  }
  if (!rangeValue() && !selectedList().length) {
    alert("请先勾选账号，或填写席位范围");
    return;
  }
  const body = `${detail}\n${autoGasNote()}\n本操作使用各席位自己的私钥签名，不会改 EIP-7702。\n\n${selectionNote()}`;
  if (!(await confirmAction(title, body))) return;
  try {
    await fn();
    await refreshState();
  } catch (err) {
    alert(err.message);
  }
}

document.querySelectorAll(".tab").forEach((btn) => {
  btn.addEventListener("click", () => setTab(btn.dataset.tab));
});

$("rounds").addEventListener("change", () => {
  $("roundsCustomWrap").hidden = $("rounds").value !== "custom";
});

$("btnUnlock").addEventListener("click", async () => {
  try {
    state.view = await api("/api/unlock", { password: $("pw").value });
    wipeSecrets();
    render();
  } catch (err) {
    alert(err.message);
  }
});

$("btnLock").addEventListener("click", async () => {
  try {
    state.view = await api("/api/lock", {});
    render();
  } catch (err) {
    alert(err.message);
  }
});

$("btnReload").addEventListener("click", async () => {
  try {
    state.view = await api("/api/reload", {});
    render();
  } catch (err) {
    alert(err.message);
  }
});

async function doRefresh() {
  try {
    await refreshChain();
  } catch (err) {
    alert(err.message);
  }
}

$("btnRefresh").addEventListener("click", doRefresh);
$("btnRefreshPrepare").addEventListener("click", doRefresh);

$("btnApplyRange").addEventListener("click", () => {
  try {
    const indexes = new Set(parseRange(rangeValue()));
    const rows = (state.view && (state.view.rows || state.view.seats)) || [];
    state.selected.clear();
    rows.forEach((r) => {
      if (indexes.has(Number(r.index))) state.selected.add(r.address);
    });
    render();
  } catch (err) {
    alert(err.message);
  }
});

$("boardBody").addEventListener("change", (ev) => {
  const box = ev.target;
  if (!box.dataset.addr) return;
  if (box.checked) state.selected.add(box.dataset.addr);
  else state.selected.delete(box.dataset.addr);
  updateBoardChrome(currentRows());
});

$("boardBody").addEventListener("click", (ev) => {
  const select = ev.target.closest("[data-group-select]");
  const clear = ev.target.closest("[data-group-clear]");
  const toggle = ev.target.closest("[data-group-toggle]");
  if (select || clear) {
    if (select) setGroupSelection(Number(select.dataset.groupSelect), true);
    if (clear) setGroupSelection(Number(clear.dataset.groupClear), false);
    return;
  }
  if (toggle) {
    const groupNo = Number(toggle.dataset.groupToggle);
    if (state.collapsedGroups.has(groupNo)) state.collapsedGroups.delete(groupNo);
    else state.collapsedGroups.add(groupNo);
    render();
  }
});

$("groupPills").addEventListener("click", (ev) => {
  const btn = ev.target.closest("[data-group-pick]");
  if (!btn) return;
  const groupNo = Number(btn.dataset.groupPick);
  const group = seatGroups(currentRows()).find((item) => item.n === groupNo);
  if (!group) return;
  const allOn = group.rows.length && groupSelectedCount(group) === group.rows.length;
  setGroupSelection(groupNo, !allOn);
});

$("btnToggleBoard").addEventListener("click", () => {
  state.boardOpen = !state.boardOpen;
  updateBoardChrome(currentRows());
});

$("btnLogPause").addEventListener("click", () => {
  state.logPaused = !state.logPaused;
  state.pausedLog = state.logPaused ? ((state.view && state.view.log) || []).slice() : null;
  if (state.view) renderLog(state.view);
});

$("btnLogClear").addEventListener("click", () => {
  const lines = (state.view && state.view.log) || [];
  lines.forEach((line) => state.clearedLogKeys.add(logKey(line)));
  if (state.pausedLog) state.pausedLog = [];
  if (state.view) renderLog(state.view);
});

$("logFollow").addEventListener("change", () => {
  if (state.view) renderLog(state.view);
});

document.querySelectorAll("[data-pick]").forEach((btn) => {
  btn.addEventListener("click", () => {
    const rows = (state.view && (state.view.rows || state.view.seats)) || [];
    if (btn.dataset.pick === "all") rows.forEach((r) => state.selected.add(r.address));
    if (btn.dataset.pick === "none") state.selected.clear();
    if (btn.dataset.pick === "ready") {
      state.selected.clear();
      (state.view.rows || []).forEach((r) => {
        if (!r.inQueue && Number(r.stamina) > 0) state.selected.add(r.address);
      });
    }
    if (btn.dataset.pick === "banners") {
      state.selected.clear();
      (state.view.rows || []).forEach((r) => {
        if (Number(r.banners) > 0) state.selected.add(r.address);
      });
    }
    render();
  });
});

$("btnPreview").addEventListener("click", async () => {
  try {
    const who = selectedList();
    if (!who.length) throw new Error("请先勾选账号");
    const res = await api("/api/preview", { who, autoFundFT: $("autoFundFT").checked, entryMode: $("entryMode").value });
    $("previewBox").hidden = false;
    const lines = (res.preview || []).map((p) =>
      `${short(p.address)}  ${p.canPlay ? "可打" : "暂不可打"}  体力 ${p.stamina ?? "—"}  ${p.method}  内部 ${p.useInternal}  钱包 ${p.walletDelta}  预计补 FT ${p.topUpFT || "0"}  预计补 Gas ${p.topUpGas || "0"}\n  ${p.reason}`
    );
    $("previewBox").textContent = `${previewSummaryText(res.summary)}\n\n${lines.join("\n\n")}`;
  } catch (err) {
    alert(err.message);
  }
});

$("btnPlay").addEventListener("click", async () => {
  const rounds = roundsValue();
  if ($("rounds").value === "custom" && (!Number.isFinite(rounds) || rounds < 1)) {
    alert("自定义局数至少为 1，也可以大于 12");
    return;
  }
  withConfirm(
    "开始每日开打",
    playConfirmText(),
    () => api("/api/play/start", actionPayload({ rounds, gasFloor: Number($("gasFloor").value), autoFundFT: $("autoFundFT").checked, entryMode: $("entryMode").value, ...autoGasPayload() })),
  );
});

$("btnStop").addEventListener("click", async () => {
  try {
    state.view = await api("/api/play/stop", {});
    render();
  } catch (err) {
    alert(err.message);
  }
});

$("btnWithdraw").addEventListener("click", () => withConfirm("提取内部奖励", "选中账号会调用 RewardLedger.withdraw()，把内部 FT 提到钱包。", () => api("/api/withdraw", actionPayload(autoGasPayload()))));
$("btnCobuild").addEventListener("click", () => withConfirm("领取共建", "选中账号会领取当前可领的共建 FT。", () => api("/api/claim-cobuild", actionPayload(autoGasPayload()))));
$("btnReferral").addEventListener("click", () => withConfirm("领取推荐奖励", "选中账号会领取推荐奖池中可领的 FT。", () => api("/api/claim-referral", actionPayload(autoGasPayload()))));
$("btnStipend").addEventListener("click", () => withConfirm("领取活跃津贴", "选中账号会调用 StateLedger 领取待领奖励。没有待领金额的账号会跳过。", () => api("/api/claim-stipend", actionPayload(autoGasPayload()))));
$("btnCollect").addEventListener("click", () => withConfirm("归集 FT 到主号", "选中队员会把钱包里的 FT 转到主号。主号自己会跳过。", () => api("/api/collect", actionPayload(autoGasPayload()))));
$("btnHarvest").addEventListener("click", () => withConfirm("领取收益并归集 FT 到主号", "每个选中账号会依次提取内部奖励、领取共建、推荐奖励、活跃津贴、帅旗日赏和御赐封赏，再把钱包 FT 归集到主号。", () => api("/api/harvest", actionPayload(autoGasPayload()))));
$("btnSweepGas").addEventListener("click", () => withConfirm(
  "回收多余 Gas 到主号",
  $("sweepAll").checked ? "全收队员多余 DAI，只留下本笔转账所需 Gas。" : `队员保留 ${$("sweepKeep").value || "0.02"} DAI，其余转回主号。`,
  () => api("/api/sweep-gas", actionPayload({ keepDAI: $("sweepKeep").value.trim() || "0.02", sweepAll: $("sweepAll").checked })),
));

$("btnPrepare").addEventListener("click", () => {
  const sect = sectChoice();
  const payload = { master: $("customMaster").value.trim(), sectMode: sect.sectMode, ...autoGasPayload() };
  if (sect.sectMode === "fixed") payload.heroId = sect.heroId;
  withConfirm(
    "一键准备（自动补 Gas + 拜师 + FT 授权）",
    `队员默认拜主号 [00]。自定义师父：${$("customMaster").value || "（未填，队员拜主号）"}。门派：${sect.label}。已拜师或已授权的项目会跳过。`,
    () => api("/api/prepare", actionPayload(payload)),
  );
});

$("btnFundGas").addEventListener("click", () => withConfirm(
  "批量补 Gas（DAI）",
  `每个队员补 ${$("gasAmount").value} DAI，由主号支付，主号至少保留 1 DAI。`,
  () => api("/api/fund-gas", actionPayload({ amount: $("gasAmount").value })),
));

$("btnFundFT").addEventListener("click", () => withConfirm(
  "批量分发 FT",
  `${$("ftMode").value === "topup" ? "补足到" : "每人转入"} ${$("ftAmount").value} FT。`,
  () => api("/api/fund-ft", actionPayload({ amount: $("ftAmount").value, mode: $("ftMode").value })),
));

$("btnSaveBatchFund").addEventListener("click", async () => {
  try {
    state.view = await api("/api/batch-fund", { contract: $("batchFundAddr").value.trim() });
    render();
  } catch (err) {
    alert(err.message);
  }
});

$("btnApproveBatchFund").addEventListener("click", async () => {
  if (state.view && state.view.locked) {
    alert("请先解锁密钥文件");
    return;
  }
  const addr = ($("batchFundAddr").value.trim() || (state.view && state.view.batchFund && state.view.batchFund.contract) || "");
  if (!addr) {
    alert("请先保存批量补币合约地址");
    return;
  }
  if (!(await confirmAction("一次性授权 FT 和 DAI", `主号将授权批量补币合约 ${addr} 使用 FT 和 DAI。Anubis DAI 走 ERC-20 授权，不会发送原生代币。`))) return;
  try {
    if ($("batchFundAddr").value.trim()) {
      state.view = await api("/api/batch-fund", { contract: $("batchFundAddr").value.trim() });
    }
    state.view = await api("/api/batch-fund/approve", {});
    render();
  } catch (err) {
    alert(err.message);
  }
});

$("btnImport").addEventListener("click", async () => {
  if (state.view && state.view.locked) {
    alert("请先解锁密钥文件");
    return;
  }
  const detail = `导入${$("importKind").value === "master" ? "主号" : "队员"} ${$("importLabel").value || ""}。私钥和助记词只保存在本机加密文件中。`;
  if (!(await confirmAction("导入账号", detail))) return;
  try {
    state.view = await api("/api/seats/import", {
      kind: $("importKind").value,
      label: $("importLabel").value,
      path: $("importPath").value.trim(),
      secret: $("importSecret").value,
      password: $("importPassword").value,
    });
    wipeSecrets();
    render();
  } catch (err) {
    wipeSecrets();
    alert(err.message);
  }
});

$("btnDerive").addEventListener("click", async () => {
  if (state.view && state.view.locked) {
    alert("请先解锁密钥文件");
    return;
  }
  const detail = `从 ${$("deriveSource").value} 派生第 ${$("deriveStart").value} 号起共 ${$("deriveCount").value} 个队员。`;
  if (!(await confirmAction("派生小号", detail))) return;
  try {
    state.view = await api("/api/seats/derive", {
      source: $("deriveSource").value,
      start: Number($("deriveStart").value),
      count: Number($("deriveCount").value),
      label: $("deriveLabel").value,
      password: $("derivePassword").value,
    });
    wipeSecrets();
    render();
  } catch (err) {
    alert(err.message);
  }
});

$("seatList").addEventListener("click", async (ev) => {
  const rename = ev.target.dataset.rename;
  const remove = ev.target.dataset.remove;
  if (!rename && !remove) return;
  const password = prompt("请输入密钥文件密码");
  if (!password) return;
  try {
    if (rename) {
      const label = prompt("新的备注名");
      if (!label) return;
      state.view = await api("/api/seats/rename", { address: rename, label, password });
    } else if (remove) {
      if (!(await confirmAction("删除账号", `只会从本地密钥文件删除 ${remove}，链上资产不会消失。`))) return;
      state.view = await api("/api/seats/remove", { address: remove, password });
      state.selected.delete(remove);
    }
    render();
  } catch (err) {
    alert(err.message);
  }
});

function setUpdateStatus(text, bad) {
  $("updateStatus").textContent = text;
  $("updateStatus").className = bad ? "bad" : "note";
}

function fillUpdateInfo(info) {
  $("updateCurrent").textContent = info.currentVersion || "—";
  $("updateLatest").textContent = info.latestVersion || "—";
  $("updateNotes").textContent = info.releaseNotes || "没有更多更新说明。";
  if (info.hasUpdate) {
    setUpdateStatus(`发现新版本 ${info.latestVersion}。可以点「立即一键更新」。更新不会改动 keys.json。`);
  } else {
    setUpdateStatus(`当前已是最新版本 ${info.currentVersion || ""}。`);
  }
}

async function checkUpdate() {
  setUpdateStatus("正在检查 GitHub 上的最新版本…");
  const info = await api("/api/update/check");
  fillUpdateInfo(info);
  return info;
}

$("btnUpdate").addEventListener("click", async () => {
  $("updateModal").hidden = false;
  $("updateCurrent").textContent = (state.view && state.view.version) || "—";
  try {
    await checkUpdate();
  } catch (err) {
    setUpdateStatus(err.message, true);
  }
});

$("btnCloseUpdate").addEventListener("click", () => {
  $("updateModal").hidden = true;
});

$("btnCheckUpdate").addEventListener("click", async () => {
  try {
    await checkUpdate();
  } catch (err) {
    setUpdateStatus(err.message, true);
  }
});

$("btnApplyUpdate").addEventListener("click", async () => {
  try {
    const info = await checkUpdate();
    if (!info.hasUpdate) return;
    const ok = await confirmAction(
      "立即一键更新",
      `将从 ${info.currentVersion} 更新到 ${info.latestVersion}。\n程序会自动下载、备份旧版并替换新版。\nkeys.json 不会被改动。\n如果正在开打或归集，请先停止任务。`,
    );
    if (!ok) return;
    setUpdateStatus("正在下载并替换新版本，请稍候…");
    const result = await api("/api/update/apply", {});
    setUpdateStatus(result.restartHint || "更新完成。请关闭程序后重新启动，并强制刷新浏览器页面。");
    alert(result.restartHint || "更新完成。请关闭程序后重新启动。");
  } catch (err) {
    setUpdateStatus(err.message, true);
    alert(err.message);
  }
});

if (!TOKEN) {
  $("rpcError").hidden = false;
  $("rpcError").textContent = "请使用启动时打印的完整本地链接打开页面（含 ?t= 访问令牌）。";
} else {
  refreshState().then(refreshChain).catch((err) => {
    $("rpcError").hidden = false;
    $("rpcError").textContent = err.message;
  });
}
setInterval(() => {
  if (!TOKEN) return;
  refreshState().catch(() => {});
}, 2500);
