'use strict';

const byId = (id) => document.getElementById(id);
const text = (id, value) => { byId(id).textContent = value; };
const visible = (id, show) => { byId(id).hidden = !show; };
const decimal = new Intl.NumberFormat('vi-VN', { maximumFractionDigits: 2 });
const statuses = {
  idle: 'Sẵn sàng', preparing: 'Đang chuẩn bị', waiting: 'Đang chờ đầu kia',
  connected: 'Đã thương lượng', transferring: 'Đang truyền', verifying: 'Đang tính SHA-256',
  complete: 'Đã hoàn tất', cancelled: 'Đã dừng', failed: 'Có lỗi',
};
const actions = { local: 'Bắt đầu demo', send: 'Bắt đầu gửi', receive: 'Bắt đầu nhận' };
const pendingStates = new Set(['preparing', 'waiting', 'connected', 'transferring', 'verifying']);

let mode = 'local';
let current = {};
let busy = false;
let requestVersion = 0;
let timelineKey = '';
let resultKey = '';

function selectMode(next) {
  mode = next;
  document.querySelectorAll('[data-mode]').forEach((button) => {
    button.setAttribute('aria-pressed', String(button.dataset.mode === mode));
  });
  visible('localHelp', mode === 'local');
  visible('remoteFields', mode !== 'local');
  visible('sourceField', mode === 'send');
  for (const id of ['codeField', 'passwordField', 'destinationField']) {
    visible(id, mode === 'receive');
  }
  visible('chunksField', mode !== 'receive');
  byId('chunks').required = mode !== 'receive';
  byId('relayAddress').required = mode !== 'local';
  byId('sourceFile').required = mode === 'send';
  byId('receiverCode').required = mode === 'receive';
  byId('relayPassword').required = mode === 'receive';
  if (mode === 'send') byId('relayAddress').setAttribute('list', 'addresses');
  else byId('relayAddress').removeAttribute('list');
  text('startButton', `${actions[mode]} →`);
}

function showError(error) {
  text('feedback', error || '');
  visible('feedback', Boolean(error));
}

function bytes(value) {
  if (value >= 1e9) return `${decimal.format(value / 1e9)} GB`;
  if (value >= 1e6) return `${decimal.format(value / 1e6)} MB`;
  if (value >= 1e3) return `${decimal.format(value / 1e3)} KB`;
  return `${decimal.format(value)} B`;
}

const rate = (value) => `${decimal.format(value / 1e6)} MB/s`;
const suite = (algorithm) => algorithm?.startsWith('AES') ? 'aes' : 'chacha';

function element(tag, value, className) {
  const node = document.createElement(tag);
  if (value) node.textContent = value;
  if (className) node.className = className;
  return node;
}

function showTimeline(events, receiver) {
  const key = JSON.stringify([events, receiver]);
  if (key === timelineKey) return;
  timelineKey = key;
  visible('timelineEmpty', !events.length);
  byId('timeline').replaceChildren(...events.slice().reverse().map((event) => {
    const start = event.number === 1;
    const row = element('li');
    const marker = element('span', '', 'marker');
    marker.dataset.suite = suite(event.algorithm);
    marker.setAttribute('aria-hidden', 'true');
    const details = element('div');
    details.append(
      element('div', `Epoch ${event.number} · ${event.algorithm}`, 'event-title'),
      element('div', start ? `Phiên ${event.session} · ${event.chunks} chunk/epoch` : receiver ? 'Đã gửi ACK' : 'Đã nhận ACK', 'event-hint'),
    );
    const timing = event.pauseMs === undefined ? '' : `${decimal.format(event.pauseMs)} ms`;
    const duration = element('span', timing, 'event-time');
    if (timing) duration.title = 'Thời gian chờ ranh giới epoch và ACK';
    row.append(marker, details, duration);
    return row;
  }));
}

function showResult(result) {
  const key = JSON.stringify(result);
  if (key === resultKey) return;
  resultKey = key;
  const rows = [
    ['SHA-256 tệp gửi', result.sourceHash],
    ['SHA-256 tệp nhận', result.receivedHash],
    ['Thư mục nhận', result.output],
  ].filter(([, value]) => value);
  visible('result', Boolean(rows.length));
  visible('verified', Boolean(result.verified));
  byId('resultRows').replaceChildren(...rows.map(([label, value]) => {
    const row = element('div');
    row.append(element('dt', label), element('dd', value));
    return row;
  }));
}

function render(state) {
  current = state;
  const active = pendingStates.has(state.status);
  if (active && state.mode && state.mode !== mode) selectMode(state.mode);
  byId('status').dataset.state = state.status;
  text('statusText', statuses[state.status] || statuses.idle);
  byId('route').dataset.live = String(active && Boolean(state.epoch?.number));
  text('relayEndpoint', state.relay || '—');
  text('sessionId', state.epoch?.session || '—');
  visible('invite', Boolean(state.code));
  text('inviteCode', state.code || '');
  text('invitePassword', state.password || '');
  text('bytes', state.file ? `${state.file} · ${bytes(state.bytes)} / ${bytes(state.total)}` : 'Chờ tệp');
  const percent = state.total ? Math.min(100, state.bytes * 100 / state.total) : (state.status === 'complete' ? 100 : 0);
  text('percent', state.file ? `${decimal.format(percent)}%` : '—');
  byId('progress').value = percent;
  text('rate', state.samples?.length ? rate(state.rate) : '—');
  text('peak', `Đỉnh đo được ${state.peak > 0 ? rate(state.peak) : '—'}`);
  text('elapsed', state.bytes > 0 ? `${decimal.format(state.elapsed)} s` : '—');
  text('average', `Trung bình ${state.average > 0 ? rate(state.average) : '—'}`);
  text('epoch', state.epoch?.number ? `#${state.epoch.number}` : '—');
  const algorithm = state.epoch?.algorithm;
  text('algorithm', algorithm || 'Chờ thương lượng');
  byId('algorithm').dataset.suite = algorithm ? suite(algorithm) : 'none';
  text('updateCount', `${state.updates || 0} cập nhật`);
  visible('chartIndicator', state.status === 'transferring');
  visible('chartEmpty', !state.samples?.length);
  visible('stopButton', active);
  byId('startButton').disabled = active || busy;
  byId('stopButton').disabled = busy;
  document.querySelectorAll('[data-mode], form input').forEach((control) => { control.disabled = active || busy; });
  if (state.error) showError(state.error);
  showTimeline(state.events || [], state.mode === 'receive');
  showResult(state.result || {});
  drawChart();
}

function drawChart() {
  const canvas = byId('chart');
  const { width, height } = canvas.getBoundingClientRect();
  if (!width || !height) return;
  const scale = window.devicePixelRatio || 1;
  const pixelWidth = Math.round(width * scale);
  const pixelHeight = Math.round(height * scale);
  if (canvas.width !== pixelWidth || canvas.height !== pixelHeight) {
    canvas.width = pixelWidth;
    canvas.height = pixelHeight;
  }
  const ctx = canvas.getContext('2d');
  ctx.setTransform(scale, 0, 0, scale, 0, 0);
  ctx.clearRect(0, 0, width, height);
  const left = 40, right = width - 13, top = 10, bottom = height - 25;
  const points = current.samples || [];
  const first = points[0]?.elapsed || 0;
  const start = points.length === 240 ? first : 0;
  const end = Math.max(start + 1, points.at(-1)?.elapsed || 5);
  const rawPeak = Math.max(0, ...points.map((point) => point.rate / 1e6));
  const peak = rawPeak ? Math.ceil(rawPeak * 1.08 / 4) * 4 : 4;
  const x = (elapsed) => left + (elapsed - start) / (end - start) * (right - left);
  const y = (speed) => bottom - speed / 1e6 / peak * (bottom - top);

  ctx.font = '11px Segoe UI, sans-serif';
  ctx.lineWidth = 1;
  ctx.strokeStyle = '#e6edf6';
  ctx.fillStyle = '#596982';
  ctx.textAlign = 'right';
  ctx.textBaseline = 'middle';
  for (let tick = 0; tick <= 4; tick++) {
    const value = peak * (4 - tick) / 4;
    const row = y(value * 1e6);
    ctx.beginPath();
    ctx.moveTo(left, row);
    ctx.lineTo(right, row);
    ctx.stroke();
    ctx.fillText(decimal.format(value), left - 8, row);
  }
  ctx.textBaseline = 'top';
  for (let tick = 0; tick <= 4; tick++) {
    const seconds = start + (end - start) * tick / 4;
    ctx.textAlign = tick === 0 ? 'left' : (tick === 4 ? 'right' : 'center');
    ctx.fillText(`${decimal.format(seconds)} s`, x(seconds), bottom + 9);
  }
  if (points.length === 0) return;

  const gradient = ctx.createLinearGradient(0, top, 0, bottom);
  gradient.addColorStop(0, '#7da6fa72');
  gradient.addColorStop(1, '#dce9ff25');
  ctx.beginPath();
  ctx.moveTo(x(first), bottom);
  for (const point of points) ctx.lineTo(x(point.elapsed), y(point.rate));
  const last = points.at(-1);
  ctx.lineTo(x(last.elapsed), bottom);
  ctx.closePath();
  ctx.fillStyle = gradient;
  ctx.fill();

  ctx.beginPath();
  ctx.moveTo(x(first), y(points[0].rate));
  for (const point of points.slice(1)) ctx.lineTo(x(point.elapsed), y(point.rate));
  ctx.lineWidth = 2.2;
  ctx.lineJoin = 'round';
  ctx.strokeStyle = '#3463ce';
  ctx.stroke();
  ctx.beginPath();
  ctx.arc(x(last.elapsed), y(last.rate), 3, 0, Math.PI * 2);
  ctx.fillStyle = '#3463ce';
  ctx.fill();
}

async function api(path, body) {
  const options = body === undefined ? {} : {
    method: 'POST', headers: { 'X-Croc-Demo': '1', 'Content-Type': 'application/json' }, body: JSON.stringify(body),
  };
  const response = await fetch(path, options);
  if (response.status === 204) return;
  const value = await response.json();
  if (!response.ok) throw new Error(value.error || 'Không thể cập nhật phiên truyền.');
  return value;
}

document.querySelectorAll('[data-mode]').forEach((button) => {
  button.addEventListener('click', () => { selectMode(button.dataset.mode); showError(''); });
});

byId('transferForm').addEventListener('submit', async (event) => {
  event.preventDefault();
  const req = { mode };
  if (mode !== 'local') req.relay = byId('relayAddress').value;
  if (mode !== 'receive') req.chunks = Number(byId('chunks').value);
  if (mode === 'send') req.file = byId('sourceFile').value;
  if (mode === 'receive') {
    req.out = byId('destination').value;
    req.code = byId('receiverCode').value;
    req.password = byId('relayPassword').value;
  }
  busy = true;
  requestVersion++;
  render({ status: 'idle' });
  showError('');
  text('copyStatus', '');
  try {
    current = await api('/api/start', req);
  } catch (error) {
    showError(error.message);
  } finally {
    busy = false;
    render(current);
  }
});

byId('stopButton').addEventListener('click', async () => {
  busy = true;
  render(current);
  try {
    await api('/api/stop', {});
  } catch (error) {
    showError(error.message);
  } finally {
    busy = false;
    render(current);
  }
});

byId('copyInvite').addEventListener('click', async () => {
  try {
    const invite = `Relay: ${current.relay}\nMã nhận: ${current.code}\nMật khẩu relay: ${current.password}`;
    await navigator.clipboard.writeText(invite);
    text('copyStatus', 'Đã sao chép');
  } catch {
    text('copyStatus', 'Hãy sao chép từng giá trị ở trên.');
  }
});

async function poll() {
  try {
    const version = requestVersion;
    const state = await api('/api/state');
    if (!busy && version === requestVersion) render(state);
  } catch {
    byId('status').dataset.state = 'failed';
    text('statusText', 'Mất kết nối giao diện');
  } finally {
    window.setTimeout(poll, 300);
  }
}

selectMode('local');
new ResizeObserver(drawChart).observe(byId('chart'));
api('/api/addresses').then((addresses) => {
  for (const address of addresses) {
    const option = element('option');
    option.value = address.address;
    option.label = address.adapter;
    byId('addresses').append(option);
  }
}).catch(() => {});
poll();
