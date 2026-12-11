import './style.css';
import * as Go from '../wailsjs/go/main/App';
import { EventsOn } from '../wailsjs/runtime/runtime';

const $ = (s) => document.querySelector(s);
const esc = (s) => String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
const render = (tpl, n) => String(tpl || '').split('{n}').join(String(n));

const NAMES = { youtube: 'YouTube', facebook: 'Facebook Page', tiktok: 'TikTok' };
const SERVER_HINT = {
  youtube: 'rtmp://a.rtmp.youtube.com/live2',
  facebook: 'rtmps://live-api-s.facebook.com:443/rtmp/',
  tiktok: 'Lấy trong TikTok LIVE Studio / LIVE Center → Server URL',
};

let st = null;          // State từ Go
let cfg = null;         // bản cấu hình đang sửa
let ready = null;       // gợi ý buổi kế
let sessionThumb = '';  // ảnh riêng buổi này
let titleEdited = false;
let descEdited = false;
let fbPages = [];
let playlists = null;
let lastStats = null;
let logLines = [];
let checks = null;
let busy = {};
let updInfo = null;      // bản mới trên GitHub
let updProgress = null;  // {done,total} khi đang tải
let pending = {}; // ô mật (key, secret, token) đã gõ nhưng chưa lưu — giữ qua các lần vẽ lại

function toast(msg, isErr) {
  const t = document.createElement('div');
  t.className = 'toast' + (isErr ? ' err' : '');
  t.textContent = msg;
  document.body.appendChild(t);
  setTimeout(() => t.remove(), isErr ? 7000 : 3500);
}

async function act(key, fn) {
  if (busy[key]) return;
  busy[key] = true;
  draw();
  try {
    return await fn();
  } catch (e) {
    toast(String(e), true);
  } finally {
    busy[key] = false;
    draw();
  }
}

async function refresh() {
  st = await Go.GetState();
  cfg = JSON.parse(JSON.stringify(st.config));
}

// ---------------------------------------------------------------- vẽ
function draw() {
  const run = st?.run;
  let body;
  if (!st) body = '<div class="muted">Đang tải…</div>';
  else if (run && run.phase === 'recover') body = viewRecover(run);
  else if (st.phase === 'setup') body = viewSetup();
  else if (st.phase === 'live' || st.phase === 'ending') body = viewLive();
  else if (st.phase === 'done') body = viewDone();
  else body = viewReady();

  const showGear = st && ['ready', 'done'].includes(st.phase) && !(run && run.phase === 'recover');
  const keepScroll = $('main')?.scrollTop || 0;
  $('#app').innerHTML = `
    <header class="top"><span class="dot"></span><h1>RobloxLive</h1>
      <span class="muted">${esc(cfg?.gameName || '')}</span><span class="spacer"></span>
      ${updInfo && !updProgress ? `<button class="primary" id="doupdate" title="${esc(updInfo.notes)}">⬆ Cập nhật bản ${esc(updInfo.version)}</button>` : ''}
      <span class="muted" style="font-size:12px">v${esc(st?.version || '')}</span>
      ${showGear ? '<button id="gear">⚙ Cài đặt</button>' : ''}
    </header>
    <main>${body}</main>
    ${overlay()}`;
  if ($('main')) $('main').scrollTop = keepScroll;
  bind();
}

function overlay() {
  if (!st) return '';
  if (updProgress) {
    const pct = updProgress.total ? Math.floor(updProgress.done * 100 / updProgress.total) : 0;
    return `<div class="overlay"><div class="spin"></div><h2>Đang tải bản ${esc(updInfo?.version)}… ${pct}%</h2>
      <div class="muted">Tải xong app tự khởi động lại.</div></div>`;
  }
  if (st.phase === 'countdown') {
    return `<div class="overlay"><div class="count" id="count">${countdownN ?? ''}</div>
      <div class="muted">Đang chuẩn bị bài live…</div><button id="cancel">Huỷ</button></div>`;
  }
  if (st.phase === 'starting') {
    return `<div class="overlay"><div class="spin"></div><h2>Đang mở Roblox và bắt đầu phát…</h2>
      <div class="muted">Đăng nhập Roblox nếu được hỏi.</div><button id="cancel">Huỷ</button></div>`;
  }
  if (st.phase === 'ending') {
    return `<div class="overlay"><div class="spin"></div><h2>Đang kết thúc và đăng bản ghi…</h2></div>`;
  }
  return '';
}

// ---------- Sẵn sàng
function viewReady() {
  if (!ready) return '<div class="muted">Đang soạn bài live kế tiếp…</div>';
  const chips = (ready.platforms || []).map((p) =>
    `<span class="chip ${p.ok ? 'ok' : 'bad'}" title="${esc(p.detail)}"><span class="d"></span>${NAMES[p.id]}
     <span class="muted">${p.mode === 'api' ? esc(p.detail) : 'key'}</span></span>`).join('');
  const warns = (ready.warnings || []).map((w) => `<li>${esc(w)}</li>`).join('');
  const keyPlats = (ready.platforms || []).filter((p) => p.mode === 'key');
  return `
  <div class="ready">
    <div class="card">
      <h2>Bài live tập này <span class="muted" style="font-weight:400">— gợi ý theo mẫu, sửa hoặc bỏ qua</span></h2>
      <div class="thumbbox" style="margin-top:10px"><img id="rthumb" src="${ready.thumb || ''}"></div>
      <div class="row" style="margin-top:8px">
        <button id="sthumb" class="shrink">🖼 Ảnh khác cho buổi này</button>
        ${sessionThumb ? '<button id="sthumbreset" class="shrink">Dùng ảnh mặc định</button>' : ''}
      </div>
      <label>Tiêu đề</label><input id="rtitle" value="${esc(ready.title)}" maxlength="100">
      <label>Mô tả</label><textarea id="rdesc">${esc(ready.description)}</textarea>
    </div>
    <div>
      <div class="center">
        <div class="ep"><span class="muted">Tập</span>
          <button id="epm">−</button><input id="rep" type="number" min="1" value="${ready.episode}"><button id="epp">+</button>
        </div>
        <button class="livebtn" id="golive" ${ready.canLive ? '' : 'disabled'}>LIVE</button>
        <div class="chips">${chips || '<span class="muted">Chưa bật nền tảng nào</span>'}</div>
        ${Object.keys(ready.fromChannel || {}).length ? `<div class="muted" style="font-size:12px">Số tập lấy theo bài cũ: ${Object.entries(ready.fromChannel).map(([k, v]) => `${NAMES[k]} tập ${v || '—'}`).join(', ')}; đã lưu trong app: tập ${cfg.lastEpisode}</div>` : ''}
        ${warns ? `<ul class="warns">${warns}</ul>` : ''}
      </div>
      ${keyPlats.length ? `<div class="card"><h2>Stream key</h2><div class="hint">TikTok thường đổi key mỗi lần live — dán key mới vào đây nếu cần.</div>
        ${keyPlats.map((p) => `<label>${NAMES[p.id]}</label><div class="row"><input id="qk_${p.id}" type="password" placeholder="Dán key mới (để trống = giữ key cũ)"><button class="shrink" data-qk="${p.id}">Lưu</button></div>`).join('')}</div>` : ''}
    </div>
  </div>`;
}

// ---------- Đang live
function fmtTime(s) {
  s = Math.max(0, Math.floor(s || 0));
  const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), x = s % 60;
  return `${h}:${String(m).padStart(2, '0')}:${String(x).padStart(2, '0')}`;
}

function viewLive() {
  const run = st.run || {};
  const s = lastStats?.stats || {};
  const tmap = Object.fromEntries((s.targets || []).map((t) => [t.platform, t]));
  const STATE = { connecting: ['Đang kết nối', 'bad'], live: ['Đang phát', 'live'], retrying: ['Đang nối lại', 'bad'], failed: ['Lỗi', 'err'] };
  const rows = (run.sessions || []).map((ses) => {
    const t = tmap[ses.platform] || {};
    const [txt, cls] = STATE[t.state] || ['…', ''];
    return `<tr><td><span class="chip ${cls}"><span class="d"></span>${NAMES[ses.platform]}</span></td>
      <td>${esc(txt)}${ses.mode === 'api' ? (ses.live ? ' · <b style="color:var(--red)">ĐANG LIVE</b>' : ' · chờ nền tảng nhận hình') : ''}</td>
      <td class="muted">${t.kbps ? t.kbps + ' kbps' : ''}</td>
      <td>${ses.watchUrl ? `<button class="link" data-url="${esc(ses.watchUrl)}">Mở trang xem</button>` : ''}</td>
      <td class="errtxt">${esc(t.error || ses.error || '')}</td></tr>`;
  }).join('');
  return `
  <div class="card">
    <div class="livehead"><span class="onair">ON AIR</span><span class="timer" id="timer">${fmtTime(lastStats?.elapsed)}</span></div>
    <div style="text-align:center;margin:6px 0 16px" class="muted">${esc(run.title)}</div>
    ${s.stalled ? '<div class="warn" style="text-align:center;margin-bottom:10px">⚠ Không nhận được hình mới — cửa sổ Roblox bị thu nhỏ hoặc game bị treo?</div>' : ''}
    ${s.error ? `<div class="errtxt" style="text-align:center;margin-bottom:10px">${esc(s.error)}</div>` : ''}
    ${s.audioError ? `<div class="warn" style="text-align:center;margin-bottom:10px">Âm thanh: ${esc(s.audioError)}</div>` : ''}
    <div class="stats">
      <div class="stat"><div class="k">FPS</div><div class="v">${(s.fps || 0).toFixed(0)}</div></div>
      <div class="stat"><div class="k">Bitrate</div><div class="v">${Math.round(s.kbps || 0)} <span class="muted" style="font-size:12px">kbps</span></div></div>
      <div class="stat"><div class="k">Khung rớt</div><div class="v">${s.dropped || 0}</div></div>
      <div class="stat"><div class="k">Bộ mã hoá</div><div class="v" style="font-size:16px">${esc(s.encoder || '')}${s.restarts ? ` · khởi lại ${s.restarts}` : ''}</div></div>
    </div>
  </div>
  <div class="card"><table class="tg">${rows}</table></div>
  <div style="display:flex;justify-content:center;margin:10px 0 20px"><button class="livebtn end" id="endlive">END LIVE</button></div>
  <div class="card"><h2>Nhật ký</h2><div class="log" id="log">${esc(logLines.slice(-80).join('\n'))}</div></div>`;
}

function viewDone() {
  const run = st.run || {};
  const rows = (run.sessions || []).map((s) => `<tr><td>${NAMES[s.platform]}</td>
    <td>${s.ended || s.mode === 'key' ? '✅ Đã kết thúc' : '⚠ Chưa kết thúc'}</td>
    <td>${s.watchUrl ? `<button class="link" data-url="${esc(s.watchUrl)}">Xem bản ghi</button>` : ''}</td>
    <td class="errtxt">${esc(s.error || '')}</td></tr>`).join('');
  return `<div class="card" style="max-width:760px;margin:30px auto;text-align:center">
    <h2 style="font-size:22px">Xong buổi live tập ${run.episode}</h2>
    <div class="muted" style="margin-bottom:14px">${esc(run.title)}</div>
    <table class="tg" style="text-align:left">${rows}</table>
    <div style="margin-top:18px"><button class="primary" id="dismiss">Về màn hình chính</button></div></div>`;
}

function viewRecover(run) {
  return `<div class="card" style="max-width:700px;margin:40px auto;text-align:center">
    <h2 style="font-size:20px">Buổi live trước chưa kết thúc</h2>
    <p class="muted">${esc(run.title)} — có thể app đã bị tắt giữa chừng. Bấm END để kết thúc bài trên các nền tảng và đưa bản ghi lên.</p>
    <button class="livebtn end" id="endlive">END LIVE</button></div>`;
}

// ---------- Cài đặt
function opt(v, cur, label) { return `<option value="${esc(v)}" ${String(v) === String(cur) ? 'selected' : ''}>${esc(label ?? v)}</option>`; }

function platCard(id) {
  const p = cfg.platforms[id];
  const info = st.platforms[id] || {};
  const canApi = id !== 'tiktok';
  const api = canApi && p.mode === 'api';
  let status;
  if (!p.enabled) status = '<span class="badge">Tắt</span>';
  else if (api) status = info.connected && (p.channelTitle || p.pageName) ? `<span class="badge ok">${esc(p.channelTitle || p.pageName)}</span>` : '<span class="badge warn">Chưa đăng nhập</span>';
  else status = info.hasKey ? '<span class="badge ok">Đã có key</span>' : '<span class="badge warn">Chưa có key</span>';

  let inner = '';
  if (p.enabled) {
    inner += canApi ? `<div style="margin-top:8px">
      <label class="inline"><input type="radio" name="mode_${id}" value="api" ${api ? 'checked' : ''} data-f="mode" data-p="${id}"> Đăng nhập (app tự tạo bài, tiêu đề, ${id === 'youtube' ? 'thumbnail, ' : ''}công khai sau live)</label>
      <label class="inline"><input type="radio" name="mode_${id}" value="key" ${!api ? 'checked' : ''} data-f="mode" data-p="${id}"> Chỉ stream key (app chỉ đẩy hình)</label></div>` : '';
    if (!api) {
      inner += `<div class="row"><div><label>Server RTMP(S)</label><input id="srv_${id}" value="${esc(p.server)}" placeholder="${esc(SERVER_HINT[id])}"></div>
        <div><label>Stream key ${info.hasKey ? '(đã lưu — gõ để thay)' : ''}</label><input id="key_${id}" type="password" value="${esc(pending['key_' + id])}" placeholder="${info.hasKey ? '••••••••' : 'Dán stream key'}"></div></div>`;
      if (id === 'youtube') inner += '<div class="hint">YouTube Studio → Phát trực tiếp → Khoá sự kiện phát trực tiếp. Chế độ này không tự đặt tiêu đề/thumbnail.</div>';
      if (id === 'tiktok') inner += '<div class="hint">Chỉ tài khoản TikTok có quyền LIVE bằng phần mềm (stream key) mới dùng được. Tiêu đề live đặt bên TikTok.</div>';
    } else if (id === 'youtube') {
      inner += `
        <div class="row" style="margin-top:6px">
          <div><label>File OAuth client (Google Cloud → Desktop app)</label>
            <div class="muted" style="font-size:12px;word-break:break-all">${p.clientFile ? esc(p.clientFile) : 'Chưa chọn'}</div></div>
          <button class="shrink" id="ytclient">Chọn client_secret.json</button>
          <button class="shrink primary" id="ytconnect" ${p.clientFile ? '' : 'disabled'}>${busy.yt ? 'Đang chờ trình duyệt…' : (info.connected ? 'Kết nối lại' : 'Đăng nhập Google')}</button>
          ${info.connected ? '<button class="shrink" id="ytdisc">Ngắt</button>' : ''}
        </div>
        <div class="grid3">
          <div><label>Chế độ hiển thị lúc live</label><select data-f="privacy" data-p="youtube">${opt('public', p.privacy, 'Công khai')}${opt('unlisted', p.privacy, 'Không công khai')}${opt('private', p.privacy, 'Riêng tư')}</select></div>
          <div><label>Độ trễ</label><select data-f="latency" data-p="youtube">${opt('normal', p.latency, 'Thường (chất lượng tốt nhất)')}${opt('low', p.latency, 'Thấp')}${opt('ultraLow', p.latency, 'Cực thấp')}</select></div>
          <div><label>Playlist thêm vào sau live</label><div class="row"><select data-f="playlistId" data-p="youtube">${opt('', p.playlistId, '— Không —')}${(playlists || []).map((x) => opt(x.id, p.playlistId, x.title)).join('')}${p.playlistId && !playlists ? opt(p.playlistId, p.playlistId, p.playlistId) : ''}</select><button class="shrink" id="ytpl" ${info.connected ? '' : 'disabled'}>↻</button></div></div>
        </div>
        <label class="inline"><input type="checkbox" data-f="publicAfter" data-p="youtube" ${p.publicAfter ? 'checked' : ''}> END xong đổi bản ghi sang Công khai</label>
        <label class="inline"><input type="checkbox" data-f="madeForKids" data-p="youtube" ${p.madeForKids ? 'checked' : ''}> Dành cho trẻ em</label>
        <label class="inline"><input type="checkbox" data-f="enableDvr" data-p="youtube" ${p.enableDvr ? 'checked' : ''}> Cho tua lại (DVR)</label>
        <label class="inline"><input type="checkbox" data-f="useLastFromChannel" data-p="youtube" ${p.useLastFromChannel ? 'checked' : ''}> Đọc số tập từ bài live cũ trên kênh</label>
        <div style="margin-top:6px"><button id="ytthumb" ${info.connected ? '' : 'disabled'}>Lấy thumbnail live gần nhất làm ảnh nền</button></div>`;
    } else if (id === 'facebook') {
      inner += `
        <div class="hint">Cần 1 Facebook App (developers.facebook.com) có Facebook Login, thêm <b>http://localhost:53682/</b> vào Valid OAuth Redirect URIs. Hoặc dán thẳng Page access token.</div>
        <div class="row">
          <div><label>App ID</label><input data-f="appId" data-p="facebook" value="${esc(p.appId)}"></div>
          <div><label>App Secret ${info.hasSecret ? '(đã lưu)' : ''}</label><input id="fbsecret" type="password" value="${esc(pending.fbsecret)}" placeholder="${info.hasSecret ? '••••••••' : ''}"></div>
          <button class="shrink primary" id="fbconnect">${busy.fb ? 'Đang chờ trình duyệt…' : 'Đăng nhập Facebook'}</button>
        </div>
        <div class="row"><div><label>…hoặc dán access token</label><input id="fbtoken" type="password" value="${esc(pending.fbtoken)}"></div><button class="shrink" id="fbtok">Dùng token</button></div>
        ${fbPages.length ? `<div class="row"><div><label>Chọn Page</label><select id="fbpage">${fbPages.map((x) => opt(x.id, p.pageId, x.name)).join('')}</select></div><button class="shrink primary" id="fbpick">Dùng Page này</button></div>` : ''}
        ${info.connected ? `<div style="margin-top:8px">Đang dùng Page: <b>${esc(p.pageName)}</b> <button class="link" id="fbdisc">Ngắt</button></div>` : ''}`;
    }
  }
  return `<div class="plat"><div class="head">
    <input type="checkbox" data-f="enabled" data-p="${id}" ${p.enabled ? 'checked' : ''}><b>${NAMES[id]}</b>${status}</div>${inner}</div>`;
}

function viewSetup() {
  const v = cfg.video, ts = cfg.thumbStyle;
  const encs = st.encoders || [];
  const res = `${v.width}x${v.height}`;
  return `
  <div class="card"><h2>1. Nền tảng live</h2><div class="hint">Bật nơi muốn phát. Phát nhiều nơi cùng lúc cần mạng upload ≈ bitrate × số nơi.</div>
    ${['youtube', 'facebook', 'tiktok'].map(platCard).join('')}</div>

  <div class="card"><h2>2. Game Roblox</h2>
    <div class="row"><div><label>Link game (roblox.com/games/…)</label><input id="gameUrl" value="${esc(cfg.gameUrl)}" placeholder="https://www.roblox.com/games/2753915549/Blox-Fruits"></div>
      <button class="shrink" id="gamecheck">Kiểm tra</button></div>
    <div style="margin-top:6px">${cfg.placeId ? `Game: <b>${esc(cfg.gameName || '?')}</b> <span class="muted">(placeId ${esc(cfg.placeId)})</span>` : '<span class="muted">Chưa chọn game</span>'}</div>
    <div class="row"><div><label>Đường dẫn trình mở Roblox (không bắt buộc — để trống dùng Roblox/Bloxstrap mặc định)</label><input id="launcherPath" value="${esc(cfg.launcherPath)}"></div><button class="shrink" id="pickl">Chọn…</button></div>
  </div>

  <div class="card"><h2>3. Tiêu đề mẫu & số tập</h2>
    <div class="hint">Gõ như tiêu đề thật, vd <b>Roblox - tập 1</b>: số cuối cùng là số tập, lần sau app tự gợi ý tập 2, 3… Có thể gõ <b>{n}</b> ở chỗ muốn đặt số.</div>
    <div class="row"><div style="flex:3"><label>Tiêu đề mẫu</label><input id="titleTemplate" value="${esc(cfg.titleTemplate)}"></div>
      <div><label>Tập đã live gần nhất</label><input id="lastEpisode" type="number" min="0" value="${cfg.lastEpisode}"></div></div>
    <div class="muted" style="font-size:12px;margin-top:4px" id="titlePreview"></div>
    <label>Mô tả mẫu (dùng {n} cho số tập)</label><textarea id="descTemplate">${esc(cfg.descTemplate)}</textarea>
    <label>Thẻ (cách nhau dấu phẩy)</label><input id="tags" value="${esc((cfg.tags || []).join(', '))}">
  </div>

  <div class="card"><h2>4. Thumbnail</h2>
    <div class="hint">Mỗi tập app vẽ chữ số tập lên ảnh nền gốc. Bấm vào ảnh để đặt vị trí chữ. Ở màn live vẫn chọn được ảnh khác cho riêng buổi đó.</div>
    <div class="grid2">
      <div><div class="thumbbox clickable" id="tbox"><img id="tprev"></div>
        <div class="row" style="margin-top:8px"><button class="shrink" id="pickbase">Chọn ảnh nền…</button><span class="muted" style="font-size:12px;word-break:break-all">${cfg.thumbBase ? esc(cfg.thumbBase.split(/[\\/]/).pop()) : 'Chưa có ảnh nền (nền xám)'}</span></div></div>
      <div>
        <label>Chữ trên ảnh ({n} = số tập)</label><input id="ts_text" value="${esc(ts.text)}">
        <div class="row"><div><label>Cỡ chữ</label><input id="ts_size" type="range" min="0.05" max="0.6" step="0.01" value="${ts.size}"></div>
          <div><label>Viền</label><input id="ts_stroke" type="range" min="0" max="0.25" step="0.01" value="${ts.stroke}"></div></div>
        <div class="row"><div class="shrink"><label>Màu chữ</label><input id="ts_color" type="color" value="${esc(ts.color)}"></div>
          <div class="shrink"><label>Màu viền</label><input id="ts_strokeColor" type="color" value="${esc(ts.strokeColor)}"></div>
          <div><label>Font</label><div class="row"><span class="muted" style="font-size:12px">${ts.fontFile ? esc(ts.fontFile.split(/[\\/]/).pop()) : 'Mặc định (Segoe UI Bold)'}</span><button class="shrink" id="pickfont">Đổi</button></div></div></div>
      </div>
    </div>
  </div>

  <div class="card"><h2>5. Thông số live</h2>
    <div class="grid3">
      <div><label>Độ phân giải</label><select id="res">${opt('1280x720', res, '720p')}${opt('1920x1080', res, '1080p')}${opt('2560x1440', res, '1440p')}</select></div>
      <div><label>FPS</label><select id="fps">${opt(30, v.fps)}${opt(60, v.fps)}</select></div>
      <div><label>Bitrate video (kbps)</label><input id="bitrate" type="number" min="500" step="500" value="${v.bitrateKbps}"></div>
      <div><label>Bộ mã hoá</label><select id="encoder">${opt('auto', v.encoder, 'Tự động' + (encs.length ? ` (${encs[0]})` : ''))}${['nvenc', 'qsv', 'amf', 'x264'].map((e) => opt(e, v.encoder, { nvenc: 'NVIDIA NVENC', qsv: 'Intel QuickSync', amf: 'AMD AMF', x264: 'x264 (CPU)' }[e] + (encs.length && !encs.includes(e) ? ' — máy không hỗ trợ' : ''))).join('')}</select></div>
      <div><label>Nguồn hình</label><select id="source">${opt('screen', v.source, 'Cả màn hình (ổn định, nên dùng)')}${opt('window', v.source, 'Chỉ cửa sổ Roblox (thử nghiệm)')}</select></div>
      <div><label>Màn hình số</label><input id="monitorIdx" type="number" min="0" value="${v.monitorIdx}"></div>
    </div>
    <div class="row" style="margin-top:8px">
      <div><label class="inline"><input type="checkbox" id="systemAudio" ${v.systemAudio ? 'checked' : ''}> Âm thanh máy (game)</label><input id="systemVol" type="range" min="0" max="200" value="${v.systemVol}"></div>
      <div><label class="inline"><input type="checkbox" id="mic" ${v.mic ? 'checked' : ''}> Micro mặc định</label><input id="micVol" type="range" min="0" max="200" value="${v.micVol}"></div>
      <div><label>Bitrate âm thanh</label><select id="audioKbps">${[96, 128, 160, 192, 256].map((x) => opt(x, v.audioKbps, x + ' kbps')).join('')}</select></div>
    </div>
    <div class="row" style="margin-top:8px">
      <div class="shrink"><label>Đếm ngược (giây)</label><input id="countdown" type="number" min="0" max="60" value="${cfg.countdown}" style="width:100px"></div>
      <div><label class="inline"><input type="checkbox" id="closeRobloxOnEnd" ${cfg.closeRobloxOnEnd ? 'checked' : ''}> Tắt Roblox khi END</label></div>
    </div>
  </div>

  <div class="card"><h2>6. Kiểm tra</h2><div class="hint">Thử mã hoá 4 giây và thử kết nối tới từng nền tảng (không phát gì lên mạng). Nhớ Lưu trước.</div>
    <button id="runcheck">${busy.check ? 'Đang kiểm tra…' : 'Chạy kiểm tra'}</button>
    ${checks ? `<div class="checks" style="margin-top:8px">${checks.map((c) => `<div>${c.ok ? '✅' : '❌'} <b>${esc(c.name)}</b> <span class="${c.ok ? 'muted' : 'errtxt'}">${esc(c.detail)}</span></div>`).join('')}</div>` : ''}
    ${st.ffmpeg ? '' : '<div class="errtxt" style="margin-top:6px">Không tìm thấy ffmpeg.exe — đặt ffmpeg.exe cạnh RobloxLive.exe.</div>'}
  </div>

  <div class="card"><h2>7. Phiên bản</h2>
    <div class="row"><div>Đang dùng bản <b>${esc(st.version)}</b>${updInfo ? ` — có bản mới <b>${esc(updInfo.version)}</b>` : ''}</div>
      <button class="shrink" id="checkupd" ${st.version === 'dev' ? 'disabled title="Bản tự build không tự cập nhật"' : ''}>${busy.cu ? 'Đang kiểm tra…' : 'Kiểm tra cập nhật'}</button>
      ${updInfo ? '<button class="shrink primary" id="doupdate2">Cập nhật ngay</button>' : ''}</div>
  </div>

  <div class="savebar">${st.config.setupDone ? '<button id="setupcancel">Huỷ thay đổi</button>' : ''}<button class="primary" id="save">${busy.save ? 'Đang lưu…' : 'Lưu & sang màn LIVE'}</button></div>`;
}

// ---------------------------------------------------------------- đọc form
function collect() {
  if (!st || st.phase !== 'setup' || !$('#titleTemplate')) return;
  const val = (id) => $('#' + id)?.value ?? '';
  const num = (id, d) => { const n = Number(val(id)); return Number.isFinite(n) ? n : d; };
  const chk = (id) => !!$('#' + id)?.checked;
  for (const el of document.querySelectorAll('[data-f][data-p]')) {
    const p = cfg.platforms[el.dataset.p];
    if (el.type === 'radio') { if (el.checked) p[el.dataset.f] = el.value; }
    else if (el.type === 'checkbox') p[el.dataset.f] = el.checked;
    else p[el.dataset.f] = el.value;
  }
  for (const id of ['youtube', 'facebook', 'tiktok']) if ($('#srv_' + id)) cfg.platforms[id].server = val('srv_' + id).trim();
  for (const el of document.querySelectorAll('main input[type=password]')) pending[el.id] = el.value;
  cfg.gameUrl = val('gameUrl').trim();
  cfg.launcherPath = val('launcherPath').trim();
  cfg.titleTemplate = val('titleTemplate');
  cfg.lastEpisode = Math.max(0, Math.floor(num('lastEpisode', 0)));
  cfg.descTemplate = val('descTemplate');
  cfg.tags = val('tags').split(',').map((s) => s.trim()).filter(Boolean);
  const ts = cfg.thumbStyle;
  ts.text = val('ts_text'); ts.size = num('ts_size', 0.2); ts.stroke = num('ts_stroke', 0.08);
  ts.color = val('ts_color'); ts.strokeColor = val('ts_strokeColor');
  const v = cfg.video;
  [v.width, v.height] = val('res').split('x').map(Number);
  v.fps = num('fps', 30); v.bitrateKbps = num('bitrate', 6000); v.encoder = val('encoder');
  v.source = val('source'); v.monitorIdx = num('monitorIdx', 0);
  v.systemAudio = chk('systemAudio'); v.systemVol = num('systemVol', 100);
  v.mic = chk('mic'); v.micVol = num('micVol', 100); v.audioKbps = num('audioKbps', 160);
  cfg.countdown = num('countdown', 5); cfg.closeRobloxOnEnd = chk('closeRobloxOnEnd');
}

let previewTimer;
function schedulePreview() {
  clearTimeout(previewTimer);
  previewTimer = setTimeout(async () => {
    if (!$('#tprev')) return;
    try {
      $('#tprev').src = await Go.ThumbPreview(cfg.lastEpisode + 1, cfg.thumbStyle, cfg.thumbBase || '');
    } catch (e) { /* hiện lỗi khi lưu */ }
  }, 150);
  const tp = $('#titlePreview');
  if (tp) {
    const t = cfg.titleTemplate.includes('{n}') ? cfg.titleTemplate : cfg.titleTemplate.replace(/(\d+)(\D*)$/, '{n}$2');
    tp.textContent = `Buổi tới sẽ là: ${render(t, cfg.lastEpisode + 1)}`;
  }
}

// ---------------------------------------------------------------- sự kiện
function on(sel, ev, fn) { const el = $(sel); if (el) el.addEventListener(ev, fn); }

function bind() {
  const doUpdate = () => {
    if (!confirm(`Cập nhật lên bản ${updInfo.version}? App sẽ tự tải về và khởi động lại.`)) return;
    act('upd', async () => {
      updProgress = { done: 0, total: updInfo.size || 0 };
      draw();
      try { await Go.ApplyUpdate(); } catch (e) { updProgress = null; throw e; }
    });
  };
  on('#doupdate', 'click', doUpdate);
  on('#doupdate2', 'click', doUpdate);
  on('#checkupd', 'click', () => act('cu', async () => {
    collect();
    updInfo = await Go.CheckUpdate();
    if (!updInfo) toast('Đang là bản mới nhất');
  }));
  on('#gear', 'click', async () => { await Go.OpenSetup(); await refresh(); checks = null; draw(); });
  document.querySelectorAll('[data-url]').forEach((b) => b.addEventListener('click', () => Go.OpenURL(b.dataset.url)));

  // Sẵn sàng
  const rerenderReady = async () => {
    const n = Number($('#rep').value) || 1;
    ready.episode = n;
    if (!titleEdited) { ready.title = render(cfg.titleTemplate, n); $('#rtitle').value = ready.title; }
    if (!descEdited) { ready.description = render(cfg.descTemplate, n); $('#rdesc').value = ready.description; }
    try { $('#rthumb').src = await Go.ThumbPreview(n, cfg.thumbStyle, sessionThumb); } catch (e) { toast(String(e), true); }
  };
  on('#rep', 'change', rerenderReady);
  on('#epm', 'click', () => { $('#rep').value = Math.max(1, (Number($('#rep').value) || 1) - 1); rerenderReady(); });
  on('#epp', 'click', () => { $('#rep').value = (Number($('#rep').value) || 0) + 1; rerenderReady(); });
  on('#rtitle', 'input', (e) => { titleEdited = true; ready.title = e.target.value; });
  on('#rdesc', 'input', (e) => { descEdited = true; ready.description = e.target.value; });
  on('#sthumb', 'click', () => act('st', async () => {
    const p = await Go.PickSessionThumb();
    if (p) { sessionThumb = p; ready.thumb = await Go.ThumbPreview(ready.episode, cfg.thumbStyle, p); }
  }));
  on('#sthumbreset', 'click', () => act('st', async () => {
    sessionThumb = ''; ready.thumb = await Go.ThumbPreview(ready.episode, cfg.thumbStyle, '');
  }));
  document.querySelectorAll('[data-qk]').forEach((b) => b.addEventListener('click', () => act('qk', async () => {
    const id = b.dataset.qk, k = $('#qk_' + id).value.trim();
    if (!k) return;
    await Go.SetStreamKey(id, k); toast('Đã lưu key ' + NAMES[id]); await loadReady();
  })));
  on('#golive', 'click', () => act('go', async () => {
    countdownN = cfg.countdown;
    await Go.StartLive({ episode: ready.episode, title: $('#rtitle').value.trim() || ready.title, description: $('#rdesc').value, thumbBase: sessionThumb });
  }));
  on('#cancel', 'click', () => Go.CancelLive());

  // Live / xong
  on('#endlive', 'click', () => {
    if (!confirm('Kết thúc buổi live?')) return;
    act('end', () => Go.EndLive());
  });
  on('#dismiss', 'click', async () => { await Go.Dismiss(); await refresh(); await loadReady(); });

  // Cài đặt
  if (st?.phase === 'setup' && $('#titleTemplate')) {
    document.querySelectorAll('main input, main select, main textarea').forEach((el) => {
      el.addEventListener('input', () => { collect(); schedulePreview(); });
      el.addEventListener('change', () => {
        collect();
        if (el.dataset.f === 'enabled' || el.dataset.f === 'mode') draw();
        schedulePreview();
      });
    });
    schedulePreview();
    on('#tbox', 'click', (e) => {
      const r = e.currentTarget.getBoundingClientRect();
      cfg.thumbStyle.x = +((e.clientX - r.left) / r.width).toFixed(3);
      cfg.thumbStyle.y = +((e.clientY - r.top) / r.height).toFixed(3);
      schedulePreview();
    });
    on('#gamecheck', 'click', () => act('game', async () => {
      collect();
      const g = await Go.ResolveGame(cfg.gameUrl);
      cfg.placeId = g.placeId; cfg.gameName = g.name;
    }));
    on('#pickl', 'click', () => act('pl', async () => { collect(); const p = await Go.PickLauncher(); if (p) cfg.launcherPath = p; }));
    on('#pickbase', 'click', () => act('pb', async () => { collect(); const p = await Go.PickThumbBase(); if (p) cfg.thumbBase = p; }));
    on('#pickfont', 'click', () => act('pf', async () => { collect(); const p = await Go.PickFont(); if (p) cfg.thumbStyle.fontFile = p; }));
    on('#ytclient', 'click', () => act('yc', async () => { collect(); const p = await Go.ImportYouTubeClient(); if (p) cfg.platforms.youtube.clientFile = p; }));
    on('#ytconnect', 'click', () => act('yt', async () => {
      collect();
      const t = await Go.ConnectYouTube();
      const keep = cfg; await refresh(); keepEdits(keep, ['youtube']);
      toast('Đã kết nối kênh ' + t);
    }));
    on('#ytdisc', 'click', () => act('yd', async () => { collect(); await Go.Disconnect('youtube'); const keep = cfg; await refresh(); keepEdits(keep, ['youtube']); }));
    on('#ytpl', 'click', () => act('ypl', async () => { collect(); playlists = await Go.YouTubePlaylists(); }));
    on('#ytthumb', 'click', () => act('yth', async () => { collect(); const p = await Go.UseYouTubeThumb(); if (p) { cfg.thumbBase = p; toast('Đã lấy thumbnail cũ. Nếu ảnh đã có chữ số tập cũ, nên chọn ảnh nền sạch.'); } }));
    on('#fbconnect', 'click', () => act('fb', async () => {
      collect();
      fbPages = await Go.ConnectFacebook(cfg.platforms.facebook.appId.trim(), $('#fbsecret').value.trim()) || [];
      const keep = cfg; await refresh(); keepEdits(keep, []);
    }));
    on('#fbtok', 'click', () => act('fbt', async () => { collect(); fbPages = await Go.ConnectFacebookToken($('#fbtoken').value) || []; }));
    on('#fbpick', 'click', () => act('fbp', async () => {
      collect();
      await Go.SelectFacebookPage($('#fbpage').value);
      const keep = cfg; await refresh(); keepEdits(keep, ['facebook']);
      toast('Đã chọn Page ' + cfg.platforms.facebook.pageName);
    }));
    on('#fbdisc', 'click', () => act('fd', async () => { collect(); await Go.Disconnect('facebook'); const keep = cfg; await refresh(); keepEdits(keep, ['facebook']); }));
    on('#runcheck', 'click', () => act('check', async () => { checks = await Go.RunCheck(); }));
    on('#setupcancel', 'click', async () => { await Go.CloseSetup(); await refresh(); await loadReady(); });
    on('#save', 'click', () => act('save', async () => {
      collect();
      for (const id of ['youtube', 'facebook', 'tiktok']) {
        const k = $('#key_' + id)?.value.trim();
        if (k) await Go.SetStreamKey(id, k);
      }
      await Go.SaveConfig(cfg);
      pending = {};
      await refresh();
      await loadReady();
    }));
  }
}

// Sau khi backend đổi vài trường (kết nối…), giữ các chỉnh sửa chưa lưu khác trên form.
function keepEdits(old, fromServer) {
  const fresh = cfg;
  cfg = old;
  for (const id of fromServer) cfg.platforms[id] = { ...old.platforms[id], ...pick(fresh.platforms[id], ['channelId', 'channelTitle', 'pageId', 'pageName', 'streamId', 'clientFile', 'mode', 'appId']) };
}
function pick(o, keys) { const r = {}; for (const k of keys) r[k] = o[k]; return r; }

async function loadReady() {
  ready = null; titleEdited = false; descEdited = false; sessionThumb = '';
  draw();
  if (st.phase !== 'ready') return;
  ready = await Go.PrepareNext();
  draw();
}

// ---------------------------------------------------------------- sự kiện từ Go
let countdownN = null;
EventsOn('countdown', (n) => {
  countdownN = n;
  const el = $('#count');
  if (el) { el.textContent = n; el.style.animation = 'none'; void el.offsetWidth; el.style.animation = ''; }
});
EventsOn('run', async (m) => {
  st = await Go.GetState();
  if (m.error) toast('Không bắt đầu được: ' + m.error, true);
  if (st.phase === 'ready' && !ready) await loadReady();
  else draw();
});
EventsOn('stats', (m) => {
  lastStats = m;
  if (st?.phase === 'live') {
    if (document.activeElement?.tagName === 'BUTTON') { const t = $('#timer'); if (t) t.textContent = fmtTime(m.elapsed); return; }
    draw();
  }
});
EventsOn('log', (l) => {
  logLines.push(l);
  if (logLines.length > 300) logLines.shift();
  const el = $('#log');
  if (el) { el.textContent = logLines.slice(-80).join('\n'); el.scrollTop = el.scrollHeight; }
});
EventsOn('encoders', async () => { st.encoders = (await Go.GetState()).encoders; if (st.phase === 'setup') { collect(); draw(); } });

EventsOn('update-progress', (p) => {
  updProgress = p;
  const h = document.querySelector('.overlay h2');
  if (h) h.textContent = `Đang tải bản ${updInfo?.version}… ${p.total ? Math.floor(p.done * 100 / p.total) : 0}%`;
});

(async () => {
  await refresh();
  // Kiểm tra bản mới ngầm, không chặn giao diện.
  Go.CheckUpdate().then((u) => { if (u) { updInfo = u; if (st.phase !== 'setup') draw(); else { collect(); draw(); } } }).catch(() => {});
  logLines = await Go.GetLog() || [];
  if (st.phase === 'ready') await loadReady(); else draw();
})();
