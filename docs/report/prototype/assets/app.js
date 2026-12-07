/* =========================================================================
   XCPC Hub · 原型公共脚本
   - Icon：lucide 风格线性图标（内联 SVG，离线可用）
   - Shell：控制台顶栏 + 侧边导航（与 03-信息架构 完全一致）
   - UI：弹窗 / 抽屉 / Toast / 下拉 / 分段 / 开关 / 日期时间选择器
   ========================================================================= */

const ICONS = {
  home: '<path d="M3 10.5 12 3l9 7.5"/><path d="M5 9.5V21h14V9.5"/>',
  gauge: '<path d="M12 14l4-4"/><path d="M3.3 19a10 10 0 1 1 17.4 0"/>',
  play: '<polygon points="6 4 20 12 6 20 6 4"/>',
  pause: '<rect x="6" y="4" width="4" height="16" rx="1"/><rect x="14" y="4" width="4" height="16" rx="1"/>',
  timer: '<circle cx="12" cy="13" r="8"/><path d="M12 9v4l2 2"/><path d="M9 2h6"/>',
  eye: '<path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12z"/><circle cx="12" cy="12" r="3"/>',
  shield: '<path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z"/>',
  alert: '<path d="M10.3 3.9 1.8 18a2 2 0 0 0 1.7 3h17a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0z"/><path d="M12 9v4"/><path d="M12 17h.01"/>',
  bell: '<path d="M6 8a6 6 0 0 1 12 0c0 7 3 9 3 9H3s3-2 3-9"/><path d="M10.3 21a1.9 1.9 0 0 0 3.4 0"/>',
  hand: '<path d="M18 11V6a2 2 0 0 0-4 0v5"/><path d="M14 10V4a2 2 0 0 0-4 0v6"/><path d="M10 10.5V6a2 2 0 0 0-4 0v8"/><path d="M18 8a2 2 0 1 1 4 0v6a8 8 0 0 1-8 8h-2c-2.8 0-4.5-.9-6-2.4l-3.6-3.6a2 2 0 0 1 2.8-2.8L7 15"/>',
  megaphone: '<path d="m3 11 18-5v12L3 14v-3z"/><path d="M11.6 16.8a3 3 0 1 1-5.8-1.6"/>',
  balloon: '<path d="M12 16c-3.3 0-6-3-6-7a6 6 0 0 1 12 0c0 4-2.7 7-6 7z"/><path d="M12 16l-1 2h2l-1-2"/><path d="M12 18c0 2-2 2-2 4"/>',
  printer: '<path d="M6 9V2h12v7"/><path d="M6 18H4a2 2 0 0 1-2-2v-5a2 2 0 0 1 2-2h16a2 2 0 0 1 2 2v5a2 2 0 0 1-2 2h-2"/><rect x="6" y="14" width="12" height="8"/>',
  monitor: '<rect x="2" y="3" width="20" height="14" rx="2"/><path d="M8 21h8"/><path d="M12 17v4"/>',
  settings: '<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z"/>',
  users: '<path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2"/><circle cx="9" cy="7" r="4"/><path d="M22 21v-2a4 4 0 0 0-3-3.9"/><path d="M16 3.1a4 4 0 0 1 0 7.8"/>',
  user: '<circle cx="12" cy="8" r="4"/><path d="M4 21v-1a6 6 0 0 1 6-6h4a6 6 0 0 1 6 6v1"/>',
  layout: '<rect x="3" y="3" width="18" height="18" rx="2"/><path d="M3 9h18"/><path d="M9 21V9"/>',
  grid: '<rect x="3" y="3" width="7" height="7" rx="1"/><rect x="14" y="3" width="7" height="7" rx="1"/><rect x="3" y="14" width="7" height="7" rx="1"/><rect x="14" y="14" width="7" height="7" rx="1"/>',
  file: '<path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><path d="M14 2v6h6"/>',
  fileText: '<path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><path d="M14 2v6h6"/><path d="M16 13H8"/><path d="M16 17H8"/>',
  lock: '<rect x="4" y="11" width="16" height="10" rx="2"/><path d="M8 11V7a4 4 0 0 1 8 0v4"/>',
  unlock: '<rect x="4" y="11" width="16" height="10" rx="2"/><path d="M8 11V7a4 4 0 0 1 7.8-1.3"/>',
  link: '<path d="M10 13a5 5 0 0 0 7.5.5l3-3a5 5 0 0 0-7-7l-1.7 1.7"/><path d="M14 11a5 5 0 0 0-7.5-.5l-3 3a5 5 0 0 0 7 7l1.7-1.7"/>',
  trophy: '<path d="M8 21h8"/><path d="M12 17v4"/><path d="M7 4h10v5a5 5 0 0 1-10 0V4z"/><path d="M17 5h3v2a3 3 0 0 1-3 3"/><path d="M7 5H4v2a3 3 0 0 0 3 3"/>',
  award: '<circle cx="12" cy="9" r="6"/><path d="M8.2 14 7 22l5-3 5 3-1.2-8"/>',
  download: '<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><path d="m7 10 5 5 5-5"/><path d="M12 15V3"/>',
  upload: '<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><path d="m17 8-5-5-5 5"/><path d="M12 3v12"/>',
  history: '<path d="M3 12a9 9 0 1 0 3-6.7L3 8"/><path d="M3 3v5h5"/><path d="M12 7v5l4 2"/>',
  key: '<circle cx="7.5" cy="15.5" r="5.5"/><path d="m21 2-9.6 9.6"/><path d="m15.5 7.5 3 3L22 7l-3-3"/>',
  activity: '<path d="M22 12h-4l-3 9L9 3l-3 9H2"/>',
  server: '<rect x="2" y="3" width="20" height="8" rx="2"/><rect x="2" y="13" width="20" height="8" rx="2"/><path d="M6 7h.01"/><path d="M6 17h.01"/>',
  code: '<path d="m16 18 6-6-6-6"/><path d="m8 6-6 6 6 6"/>',
  search: '<circle cx="11" cy="11" r="7"/><path d="m21 21-4.3-4.3"/>',
  plus: '<path d="M12 5v14"/><path d="M5 12h14"/>',
  minus: '<path d="M5 12h14"/>',
  x: '<path d="M18 6 6 18"/><path d="m6 6 12 12"/>',
  check: '<path d="M20 6 9 17l-5-5"/>',
  checkCircle: '<circle cx="12" cy="12" r="10"/><path d="m8 12 3 3 5-6"/>',
  xCircle: '<circle cx="12" cy="12" r="10"/><path d="m15 9-6 6"/><path d="m9 9 6 6"/>',
  info: '<circle cx="12" cy="12" r="10"/><path d="M12 16v-4"/><path d="M12 8h.01"/>',
  help: '<circle cx="12" cy="12" r="10"/><path d="M9.1 9a3 3 0 0 1 5.8 1c0 2-3 3-3 3"/><path d="M12 17h.01"/>',
  chevronDown: '<path d="m6 9 6 6 6-6"/>',
  chevronRight: '<path d="m9 18 6-6-6-6"/>',
  chevronLeft: '<path d="m15 18-6-6 6-6"/>',
  chevronsUpDown: '<path d="m7 15 5 5 5-5"/><path d="m7 9 5-5 5 5"/>',
  more: '<circle cx="12" cy="12" r="1"/><circle cx="19" cy="12" r="1"/><circle cx="5" cy="12" r="1"/>',
  moreV: '<circle cx="12" cy="12" r="1"/><circle cx="12" cy="5" r="1"/><circle cx="12" cy="19" r="1"/>',
  filter: '<path d="M22 3H2l8 9.5V19l4 2v-8.5L22 3z"/>',
  calendar: '<rect x="3" y="4" width="18" height="18" rx="2"/><path d="M16 2v4"/><path d="M8 2v4"/><path d="M3 10h18"/>',
  clock: '<circle cx="12" cy="12" r="10"/><path d="M12 6v6l4 2"/>',
  refresh: '<path d="M21 12a9 9 0 0 1-15 6.7L3 16"/><path d="M3 12a9 9 0 0 1 15-6.7L21 8"/><path d="M21 3v5h-5"/><path d="M3 21v-5h5"/>',
  power: '<path d="M18.4 6.6a9 9 0 1 1-12.8 0"/><path d="M12 2v10"/>',
  message: '<path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z"/>',
  camera: '<path d="M14.5 4h-5L7 7H4a2 2 0 0 0-2 2v9a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2V9a2 2 0 0 0-2-2h-3l-2.5-3z"/><circle cx="12" cy="13" r="3"/>',
  image: '<rect x="3" y="3" width="18" height="18" rx="2"/><circle cx="9" cy="9" r="2"/><path d="m21 15-5-5L5 21"/>',
  video: '<path d="m22 8-6 4 6 4V8z"/><rect x="2" y="6" width="14" height="12" rx="2"/>',
  maximize: '<path d="M8 3H5a2 2 0 0 0-2 2v3"/><path d="M21 8V5a2 2 0 0 0-2-2h-3"/><path d="M3 16v3a2 2 0 0 0 2 2h3"/><path d="M16 21h3a2 2 0 0 0 2-2v-3"/>',
  minimize: '<path d="M8 3v3a2 2 0 0 1-2 2H3"/><path d="M21 8h-3a2 2 0 0 1-2-2V3"/><path d="M3 16h3a2 2 0 0 1 2 2v3"/><path d="M16 21v-3a2 2 0 0 1 2-2h3"/>',
  scan: '<path d="M3 7V5a2 2 0 0 1 2-2h2"/><path d="M17 3h2a2 2 0 0 1 2 2v2"/><path d="M21 17v2a2 2 0 0 1-2 2h-2"/><path d="M7 21H5a2 2 0 0 1-2-2v-2"/><path d="M7 12h10"/>',
  qr: '<rect x="3" y="3" width="7" height="7" rx="1"/><rect x="14" y="3" width="7" height="7" rx="1"/><rect x="3" y="14" width="7" height="7" rx="1"/><path d="M14 14h3v3h-3z"/><path d="M20 14v.01"/><path d="M14 20h.01"/><path d="M17 17h4v4h-4z"/>',
  mapPin: '<path d="M20 10c0 6-8 12-8 12s-8-6-8-12a8 8 0 0 1 16 0z"/><circle cx="12" cy="10" r="3"/>',
  wifi: '<path d="M5 12.6a10 10 0 0 1 14 0"/><path d="M8.5 16.1a5 5 0 0 1 7 0"/><path d="M2 8.8a15 15 0 0 1 20 0"/><path d="M12 20h.01"/>',
  wifiOff: '<path d="m2 2 20 20"/><path d="M8.5 16.5a5 5 0 0 1 7 0"/><path d="M2 8.8a15 15 0 0 1 4.2-2.6"/><path d="M10.7 5a15 15 0 0 1 11.3 3.8"/><path d="M16.9 13a10 10 0 0 1 2.1 1.6"/><path d="M5 12.6a10 10 0 0 1 5.2-2.7"/><path d="M12 20h.01"/>',
  globe: '<circle cx="12" cy="12" r="10"/><path d="M2 12h20"/><path d="M12 2a15 15 0 0 1 4 10 15 15 0 0 1-4 10 15 15 0 0 1-4-10 15 15 0 0 1 4-10z"/>',
  cpu: '<rect x="4" y="4" width="16" height="16" rx="2"/><rect x="9" y="9" width="6" height="6"/><path d="M9 1v3M15 1v3M9 20v3M15 20v3M20 9h3M20 14h3M1 9h3M1 14h3"/>',
  terminal: '<path d="m4 17 6-6-6-6"/><path d="M12 19h8"/>',
  send: '<path d="m22 2-7 20-4-9-9-4 20-7z"/><path d="M22 2 11 13"/>',
  edit: '<path d="M12 20h9"/><path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4z"/>',
  trash: '<path d="M3 6h18"/><path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6"/><path d="M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"/>',
  copy: '<rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/>',
  external: '<path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"/><path d="M15 3h6v6"/><path d="M10 14 21 3"/>',
  logout: '<path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"/><path d="m16 17 5-5-5-5"/><path d="M21 12H9"/>',
  zap: '<path d="M13 2 3 14h9l-1 8 10-12h-9l1-8z"/>',
  flag: '<path d="M4 15s1-1 4-1 5 2 8 2 4-1 4-1V3s-1 1-4 1-5-2-8-2-4 1-4 1z"/><path d="M4 22v-7"/>',
  star: '<path d="m12 2 3.1 6.3 6.9 1-5 4.9 1.2 6.8L12 17.8 5.8 21l1.2-6.8-5-4.9 6.9-1z"/>',
  swap: '<path d="m16 3 4 4-4 4"/><path d="M20 7H4"/><path d="m8 21-4-4 4-4"/><path d="M4 17h16"/>',
  layers: '<path d="m12 2 10 5-10 5L2 7z"/><path d="m2 17 10 5 10-5"/><path d="m2 12 10 5 10-5"/>',
  package: '<path d="M16.5 9.4 7.5 4.2"/><path d="M21 16V8a2 2 0 0 0-1-1.7l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.7l7 4a2 2 0 0 0 2 0l7-4a2 2 0 0 0 1-1.7z"/><path d="M3.3 7 12 12l8.7-5"/><path d="M12 22V12"/>',
  tv: '<rect x="2" y="7" width="20" height="15" rx="2"/><path d="m17 2-5 5-5-5"/>',
  sliders: '<path d="M4 21v-7"/><path d="M4 10V3"/><path d="M12 21v-9"/><path d="M12 8V3"/><path d="M20 21v-5"/><path d="M20 12V3"/><path d="M1 14h6"/><path d="M9 8h6"/><path d="M17 16h6"/>',
  list: '<path d="M8 6h13"/><path d="M8 12h13"/><path d="M8 18h13"/><path d="M3 6h.01"/><path d="M3 12h.01"/><path d="M3 18h.01"/>',
  rewind: '<polygon points="11 19 2 12 11 5 11 19"/><polygon points="22 19 13 12 22 5 22 19"/>',
  mouse: '<rect x="6" y="3" width="12" height="18" rx="6"/><path d="M12 7v4"/>',
  usb: '<circle cx="10" cy="7" r="1"/><circle cx="4" cy="20" r="1"/><path d="M4.7 19.3 19 5"/><path d="m21 3-3 1 2 2z"/><path d="M9.3 7.7 4.7 12.3"/><path d="M14 9l2 2-6 6"/>',
  inbox: '<path d="M22 12h-6l-2 3h-4l-2-3H2"/><path d="M5.5 5.1 2 12v6a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2v-6l-3.5-6.9A2 2 0 0 0 16.8 4H7.2a2 2 0 0 0-1.7 1.1z"/>',
  arrowRight: '<path d="M5 12h14"/><path d="m12 5 7 7-7 7"/>',
  arrowLeft: '<path d="M19 12H5"/><path d="m12 19-7-7 7-7"/>',
  sparkles: '<path d="m12 3-1.9 5.8a2 2 0 0 1-1.3 1.3L3 12l5.8 1.9a2 2 0 0 1 1.3 1.3L12 21l1.9-5.8a2 2 0 0 1 1.3-1.3L21 12l-5.8-1.9a2 2 0 0 1-1.3-1.3z"/>',
  building: '<rect x="4" y="2" width="16" height="20" rx="2"/><path d="M9 22v-4h6v4"/><path d="M8 6h.01M16 6h.01M12 6h.01M12 10h.01M12 14h.01M16 10h.01M16 14h.01M8 10h.01M8 14h.01"/>',
  map: '<path d="M1 6v16l7-4 8 4 7-4V2l-7 4-8-4-7 4z"/><path d="M8 2v16"/><path d="M16 6v16"/>',
  move: '<path d="m5 9-3 3 3 3"/><path d="m9 5 3-3 3 3"/><path d="m15 19-3 3-3-3"/><path d="m19 9 3 3-3 3"/><path d="M2 12h20"/><path d="M12 2v20"/>',
  ban: '<circle cx="12" cy="12" r="10"/><path d="m4.9 4.9 14.2 14.2"/>',
  dot: '<circle cx="12" cy="12" r="4"/>',
};

function icon(name, cls = '') {
  const body = ICONS[name] || ICONS.dot;
  return `<svg class="icon ${cls}" viewBox="0 0 24 24" aria-hidden="true">${body}</svg>`;
}

/* 将页面中 <i data-icon="name" class="..."></i> 替换为 SVG */
function hydrateIcons(root = document) {
  root.querySelectorAll('i[data-icon]').forEach((el) => {
    const tmp = document.createElement('span');
    tmp.innerHTML = icon(el.dataset.icon, el.className);
    el.replaceWith(tmp.firstChild);
  });
}

/* ------------------------------------------------------------------ */
/* 控制台导航（与 docs/report/03-信息架构与导航.md 一致）               */
/* ------------------------------------------------------------------ */
const NAV = [
  {
    group: '赛中运行',
    items: [
      { key: 'overview', label: '赛况总览', icon: 'gauge', href: 'console-overview.html' },
      { key: 'schedule', label: '赛程控制', icon: 'timer', href: 'console-schedule.html' },
      { key: 'proctor', label: '监考中心', icon: 'eye', href: 'console-proctor.html', count: 3, tone: 'danger' },
      { key: 'alerts', label: '告警研判', icon: 'shield', href: 'console-alerts.html', count: 5, tone: 'warn' },
      { key: 'tickets', label: '求助工单', icon: 'hand', href: 'console-tickets.html', count: 2 },
      { key: 'broadcast', label: '广播与澄清', icon: 'megaphone', href: 'console-broadcast.html' },
      { key: 'screens', label: '大屏播控', icon: 'tv', href: 'console-screens.html' },
      { key: 'balloons', label: '气球派送', icon: 'balloon', href: 'console-balloons.html', count: 14 },
      { key: 'prints', label: '代码打印', icon: 'printer', href: 'console-prints.html' },
      { key: 'devices', label: '设备管理', icon: 'monitor', href: 'console-devices.html' },
    ],
  },
  {
    group: '赛前准备',
    items: [
      { key: 'contest', label: '赛事设置', icon: 'settings', href: 'console-contest.html' },
      { key: 'teams', label: '队伍与报名', icon: 'users', href: 'console-teams.html' },
      { key: 'groups', label: '分组与标签', icon: 'flag', href: 'console-groups.html' },
      { key: 'orgs', label: '学校与单位', icon: 'building', href: 'console-orgs.html' },
      { key: 'rooms', label: '机房与座位', icon: 'layout', href: 'console-rooms.html' },
      { key: 'seating', label: '排座', icon: 'grid', href: 'console-seating.html' },
      { key: 'materials', label: '物料打印', icon: 'fileText', href: 'console-materials.html' },
      { key: 'policy', label: '考试端策略', icon: 'lock', href: 'console-policy.html' },
      { key: 'upstream', label: '评测系统对接', icon: 'link', href: 'console-upstream.html' },
      { key: 'integrations', label: '转播与外部工具', icon: 'video', href: 'console-integrations.html' },
    ],
  },
  {
    group: '赛后',
    items: [
      { key: 'awards', label: '评奖', icon: 'trophy', href: 'console-awards.html' },
      { key: 'certs', label: '证书', icon: 'award', href: 'console-certs.html' },
      { key: 'media', label: '影像中心', icon: 'camera', href: 'console-media.html' },
      { key: 'ceremony', label: '滚榜与颁奖', icon: 'tv', href: 'console-ceremony.html' },
      { key: 'archive', label: '竞赛档案', icon: 'globe', href: 'console-media.html#archive' },
      { key: 'export', label: '数据导出', icon: 'download', href: 'console-export.html' },
    ],
  },
  {
    group: '系统',
    items: [
      { key: 'accounts', label: '账号与角色', icon: 'key', href: 'console-accounts.html' },
      { key: 'distribution', label: '客户端分发', icon: 'package', href: 'console-distribution.html' },
      { key: 'audit', label: '操作日志', icon: 'history', href: 'console-audit.html' },
      { key: 'system', label: '系统状态', icon: 'server', href: 'console-system.html' },
    ],
  },
];

/* 仅有文档设计、未制作原型的页面：点击时提示对应章节 */
const DOC_ONLY = {
  broadcast: '05 §5 广播与澄清',
  prints: '05 §7 代码打印',
  seating: '05 §12 排座',
  materials: '05 §13 物料打印',
  upstream: '05 §15 评测系统对接',
  export: '05 §19 数据导出',
  distribution: '05 §21 客户端分发',
  audit: '05 §22 操作日志',
  system: '05 §23 系统状态',
};
document.addEventListener('click', (e) => {
  const a = e.target.closest && e.target.closest('a[href]');
  if (!a) return;
  const m = (a.getAttribute('href') || '').match(/^console-([a-z]+)\.html/);
  const doc = a.dataset.doc || (m && DOC_ONLY[m[1]]);
  if (!doc) return;
  e.preventDefault();
  UI.toast(`该页面未制作原型，设计见 ${doc}`, 'info');
});

const Shell = {
  mount({ active = '', wide = false } = {}) {
    const main = document.getElementById('main');
    if (!main) return;
    const nav = NAV.map(
      (g) => `
      <div class="nav-group">
        <div class="nav-group-title">${g.group}</div>
        ${g.items
          .map(
            (it) => `
          <a class="nav-item ${it.key === active ? 'active' : ''}" href="${it.href}" ${DOC_ONLY[it.key] ? `data-doc="${DOC_ONLY[it.key]}"` : ''}>
            ${icon(it.icon)}<span>${it.label}</span>
            ${it.count ? `<span class="count ${it.tone || ''}">${it.count}</span>` : ''}
            ${DOC_ONLY[it.key] && !it.count ? '<span class="count" style="background:transparent;color:var(--text-4);font-family:inherit">仅文档</span>' : ''}
          </a>`
          )
          .join('')}
      </div>`
    ).join('');

    const shell = document.createElement('div');
    shell.className = 'console';
    shell.innerHTML = `
      <header class="topbar">
        <a class="brand" href="index.html"><span class="brand-logo">X</span>XCPC Hub</a>
        <div class="contest-switch" data-dropdown="contest-menu">
          <span class="stage-pill">进行中</span>
          <span class="name">2026 浙江省大学生程序设计竞赛</span>
          <span class="muted num" style="margin-left:auto">剩余 03:18:44</span>
          ${icon('chevronsUpDown', 'icon-sm')}
        </div>
        <div class="search" onclick="UI.openModal('cmdk')">${icon('search')}<span>搜索队伍、机位、设备、人员</span><kbd>Ctrl K</kbd></div>
        <div class="spacer"></div>
        <div class="clock"><span class="dot"></span><span class="num" id="clock">10:41:16</span></div>
        <button class="icon-btn" title="通知" onclick="UI.toggleDrawer('notify-drawer')">${icon('bell', 'icon-lg')}<span class="badge-dot">5</span></button>
        <button class="icon-btn" title="帮助">${icon('help', 'icon-lg')}</button>
        <div class="user-menu" data-dropdown="user-menu">
          <span class="avatar">林</span>
          <div class="meta"><span>林知远</span><small>赛事主管 · 技术支持</small></div>
          ${icon('chevronDown', 'icon-sm')}
        </div>
      </header>
      <aside class="sidebar">${nav}</aside>`;
    main.parentNode.insertBefore(shell, main);
    shell.appendChild(main);
    main.classList.add('main');
    if (wide) main.querySelector('.page')?.classList.add('page-wide');

    document.body.insertAdjacentHTML(
      'beforeend',
      `
      <div class="dropdown hidden" id="contest-menu" style="top:52px;left:240px;width:380px">
        <div class="group-label">当前赛事</div>
        <div class="item"><span class="stage-pill">进行中</span>2026 浙江省大学生程序设计竞赛</div>
        <div class="group-label">其他赛事</div>
        <div class="item"><span class="stage-pill prep">筹备中</span>2026 校赛 · 新生组</div>
        <div class="item"><span class="stage-pill prep">已结束</span>2026 省赛热身赛</div>
        <div class="divider"></div>
        <div class="item">${icon('plus')}新建赛事</div>
        <div class="item">${icon('list')}全部赛事</div>
      </div>
      <div class="dropdown hidden" id="user-menu" style="top:52px;right:16px;width:240px">
        <div style="padding:10px 10px 8px"><div style="font-weight:500">林知远</div><div class="muted" style="font-size:12px">赛事主管、技术支持 · 全部机房</div></div>
        <div class="divider"></div>
        <div class="item">${icon('user')}个人设置</div>
        <div class="item">${icon('monitor')}切换到移动端</div>
        <div class="item">${icon('tv')}打开大屏</div>
        <div class="divider"></div>
        <div class="item danger">${icon('logout')}退出登录</div>
      </div>
      <div class="mask" id="cmdk" onclick="if(event.target===this)UI.closeModal('cmdk')" style="align-items:flex-start;padding-top:12vh">
        <div class="modal" style="width:620px">
          <div style="padding:14px 16px;border-bottom:1px solid var(--border)" class="row">${icon('search', 'icon-lg')}<input class="input" style="border:0;box-shadow:none;font-size:16px" placeholder="输入队名、学校、机位号、设备名…" value="302-0"></div>
          <div style="padding:8px">
            <div class="dropdown" style="position:static;box-shadow:none;border:0;padding:0">
              <div class="group-label">队伍</div>
              <div class="item">${icon('users')}<span><b>星辰大海</b> · 浙江工业大学</span><span class="muted" style="margin-left:auto">302-008</span></div>
              <div class="item">${icon('users')}<span><b>AC 自动机</b> · 杭州电子科技大学</span><span class="muted" style="margin-left:auto">302-009</span></div>
              <div class="group-label">机位</div>
              <div class="item">${icon('mapPin')}302-001 ~ 302-040 · 实训楼 302 机房</div>
              <div class="group-label">操作</div>
              <div class="item">${icon('megaphone')}发布广播<span class="muted" style="margin-left:auto"><kbd>B</kbd></span></div>
              <div class="item">${icon('pause')}全场暂停<span class="muted" style="margin-left:auto">需二次确认</span></div>
            </div>
          </div>
        </div>
      </div>
      <div class="drawer-mask" id="notify-drawer" onclick="if(event.target===this)UI.toggleDrawer('notify-drawer')">
        <div class="drawer" style="width:400px">
          <div class="card-header"><h3>通知</h3><div class="extra"><button class="btn btn-text btn-sm">全部已读</button></div></div>
          <div class="tabs"><div class="tab active">全部 <span class="count">5</span></div><div class="tab">告警</div><div class="tab">工单</div><div class="tab">系统</div></div>
          <div style="overflow-y:auto;flex:1">
            ${[
              ['danger', '高危 · 302-017 检测到未授权浏览器访问', '星辰大海 · 浙江工业大学', '刚刚'],
              ['warn', '求助 · 303-004 键盘失灵', '二分查找人生 · 浙江理工大学', '2 分钟前'],
              ['warn', '可疑 · 302-022 USB 存储设备接入', '动态规划大师', '6 分钟前'],
              ['info', '代码打印机 · 302 机房缺纸', '打印端 printer-302', '12 分钟前'],
              ['ok', '上游评测同步恢复', 'ZJYYCOJ', '20 分钟前'],
            ]
              .map(
                ([t, a, b, c]) =>
                  `<div style="padding:14px 20px;border-bottom:1px solid var(--gray-100);display:flex;gap:12px"><span class="status ${t}"></span><div class="grow"><div>${a}</div><div class="muted" style="font-size:12px">${b} · ${c}</div></div></div>`
              )
              .join('')}
          </div>
        </div>
      </div>
      <div class="toast-stack" id="toast-stack"></div>`
    );
    UI.bindDropdowns();
    hydrateIcons();
    UI.startClock();
  },
};

/* ------------------------------------------------------------------ */
/* 通用交互                                                            */
/* ------------------------------------------------------------------ */
const UI = {
  openModal(id) {
    document.getElementById(id)?.classList.add('open');
  },
  closeModal(id) {
    document.getElementById(id)?.classList.remove('open');
  },
  toggleDrawer(id) {
    document.getElementById(id)?.classList.toggle('open');
  },
  toast(text, tone = 'ok', undo = false) {
    let stack = document.getElementById('toast-stack');
    if (!stack) {
      stack = document.createElement('div');
      stack.className = 'toast-stack';
      stack.id = 'toast-stack';
      document.body.appendChild(stack);
    }
    const ic = { ok: 'checkCircle', warn: 'alert', danger: 'xCircle', info: 'info' }[tone] || 'info';
    const el = document.createElement('div');
    el.className = `toast ${tone}`;
    el.innerHTML = `${icon(ic)}<span>${text}</span>${undo ? '<span class="undo">撤销</span>' : ''}`;
    stack.appendChild(el);
    setTimeout(() => el.remove(), 3200);
  },
  bindDropdowns() {
    document.querySelectorAll('[data-dropdown]').forEach((trigger) => {
      if (trigger.__bound) return;
      trigger.__bound = true;
      trigger.addEventListener('click', (e) => {
        e.stopPropagation();
        const menu = document.getElementById(trigger.dataset.dropdown);
        const wasHidden = menu.classList.contains('hidden');
        document.querySelectorAll('.dropdown[id]').forEach((d) => d.classList.add('hidden'));
        if (wasHidden) menu.classList.remove('hidden');
      });
    });
    if (!document.__ddBound) {
      document.__ddBound = true;
      document.addEventListener('click', () => document.querySelectorAll('.dropdown[id]').forEach((d) => d.classList.add('hidden')));
      document.addEventListener('keydown', (e) => {
        if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
          e.preventDefault();
          UI.openModal('cmdk');
        }
        if (e.key === 'Escape') document.querySelectorAll('.mask.open').forEach((m) => m.classList.remove('open'));
      });
    }
  },
  bindSegmented(root = document) {
    root.querySelectorAll('.segmented, .m-segment').forEach((seg) => {
      seg.querySelectorAll('button').forEach((b) =>
        b.addEventListener('click', () => {
          seg.querySelectorAll('button').forEach((x) => x.classList.remove('active'));
          b.classList.add('active');
        })
      );
    });
  },
  bindSwitches(root = document) {
    root.querySelectorAll('.switch').forEach((s) => s.addEventListener('click', () => s.classList.toggle('on')));
  },
  bindTabs(root = document) {
    root.querySelectorAll('.tabs').forEach((tabs) => {
      tabs.querySelectorAll('.tab').forEach((t) =>
        t.addEventListener('click', () => {
          tabs.querySelectorAll('.tab').forEach((x) => x.classList.remove('active'));
          t.classList.add('active');
          const target = t.dataset.pane;
          if (target) {
            const group = tabs.dataset.group;
            document.querySelectorAll(`[data-pane-group="${group}"]`).forEach((p) => p.classList.add('hidden'));
            document.getElementById(target)?.classList.remove('hidden');
          }
        })
      );
    });
  },
  bindOptionCards(root = document) {
    root.querySelectorAll('[data-option-group]').forEach((group) => {
      group.querySelectorAll('.option-card').forEach((c) =>
        c.addEventListener('click', () => {
          group.querySelectorAll('.option-card').forEach((x) => x.classList.remove('active'));
          c.classList.add('active');
          group.dispatchEvent(new CustomEvent('change', { detail: c.dataset.value }));
        })
      );
    });
  },
  startClock() {
    const el = document.getElementById('clock');
    if (!el) return;
    const base = new Date();
    base.setHours(10, 41, 16);
    const t0 = Date.now();
    setInterval(() => {
      const d = new Date(base.getTime() + (Date.now() - t0));
      el.textContent = d.toLocaleTimeString('zh-CN', { hour12: false });
    }, 1000);
  },

  /* 日期时间选择器：<div class="picker" data-datetime="2026-12-06 09:00"></div> */
  bindDateTimePickers(root = document) {
    root.querySelectorAll('.picker[data-datetime]').forEach((p) => {
      const [dateStr, timeStr] = p.dataset.datetime.split(' ');
      const [Y, M, D] = dateStr.split('-').map(Number);
      const [h, m] = (timeStr || '09:00').split(':').map(Number);
      const state = { Y, M, D, h, m };
      const wk = ['日', '一', '二', '三', '四', '五', '六'];
      const fmt = () => `${state.Y} 年 ${state.M} 月 ${state.D} 日（周${wk[new Date(state.Y, state.M - 1, state.D).getDay()]}）${String(state.h).padStart(2, '0')}:${String(state.m).padStart(2, '0')}`;
      p.innerHTML = `<div class="picker-trigger">${icon('calendar')}<span class="val grow">${fmt()}</span>${icon('chevronDown', 'icon-sm')}</div>`;
      const trigger = p.querySelector('.picker-trigger');
      let panel = null;
      const render = () => {
        const first = new Date(state.Y, state.M - 1, 1).getDay();
        const days = new Date(state.Y, state.M, 0).getDate();
        let cells = wk.map((w) => `<div class="w">${w}</div>`).join('');
        for (let i = 0; i < first; i++) cells += '<div></div>';
        for (let d = 1; d <= days; d++) cells += `<div class="d ${d === state.D ? 'sel' : ''} ${d === 2 && state.M === 12 ? 'today' : ''}" data-d="${d}">${d}</div>`;
        const hours = Array.from({ length: 24 }, (_, i) => `<div class="${i === state.h ? 'sel' : ''}" data-h="${i}">${String(i).padStart(2, '0')}</div>`).join('');
        const mins = Array.from({ length: 12 }, (_, i) => i * 5).map((v) => `<div class="${v === state.m ? 'sel' : ''}" data-m="${v}">${String(v).padStart(2, '0')}</div>`).join('');
        panel.innerHTML = `
          <div>
            <div class="cal">
              <div class="cal-head"><button class="icon-btn" data-nav="-1">${icon('chevronLeft')}</button><span>${state.Y} 年 ${state.M} 月</span><button class="icon-btn" data-nav="1">${icon('chevronRight')}</button></div>
              <div class="cal-grid">${cells}</div>
            </div>
            <div class="picker-foot"><button class="btn btn-text btn-sm" data-today>今天</button><button class="btn btn-primary btn-sm" data-ok>确定</button></div>
          </div>
          <div class="time-cols"><div class="time-col">${hours}</div><div class="time-col">${mins}</div></div>`;
        panel.querySelectorAll('[data-d]').forEach((c) => c.addEventListener('click', (e) => { e.stopPropagation(); state.D = +c.dataset.d; render(); }));
        panel.querySelectorAll('[data-h]').forEach((c) => c.addEventListener('click', (e) => { e.stopPropagation(); state.h = +c.dataset.h; render(); }));
        panel.querySelectorAll('[data-m]').forEach((c) => c.addEventListener('click', (e) => { e.stopPropagation(); state.m = +c.dataset.m; render(); }));
        panel.querySelectorAll('[data-nav]').forEach((c) => c.addEventListener('click', (e) => { e.stopPropagation(); state.M += +c.dataset.nav; if (state.M > 12) { state.M = 1; state.Y++; } if (state.M < 1) { state.M = 12; state.Y--; } render(); }));
        panel.querySelector('[data-ok]').addEventListener('click', (e) => { e.stopPropagation(); close(); });
        panel.querySelector('[data-today]').addEventListener('click', (e) => { e.stopPropagation(); state.Y = 2026; state.M = 12; state.D = 2; render(); });
        panel.addEventListener('click', (e) => e.stopPropagation());
        p.querySelector('.val').textContent = fmt();
        panel.querySelectorAll('.time-col .sel').forEach((s) => s.parentElement.scrollTop = s.offsetTop - 100);
      };
      const close = () => { panel?.remove(); panel = null; trigger.classList.remove('open'); };
      trigger.addEventListener('click', (e) => {
        e.stopPropagation();
        if (panel) return close();
        panel = document.createElement('div');
        panel.className = 'picker-panel';
        p.appendChild(panel);
        trigger.classList.add('open');
        render();
      });
      document.addEventListener('click', close);
    });
  },

  /* 时长选择：<div data-duration="300"></div> → 小时/分钟步进器 */
  bindDurations(root = document) {
    root.querySelectorAll('[data-duration]').forEach((el) => {
      let total = +el.dataset.duration;
      const step = +(el.dataset.step || 15);
      const draw = () => {
        const h = Math.floor(total / 60), m = total % 60;
        el.innerHTML = `<div class="row" style="gap:0">
          <button class="btn" style="border-radius:8px 0 0 8px;width:34px;padding:0" data-dec>${icon('minus')}</button>
          <div class="input" style="border-radius:0;border-left:0;border-right:0;width:150px;display:flex;align-items:center;justify-content:center" ><span class="num">${h}</span>&nbsp;小时&nbsp;<span class="num">${String(m).padStart(2, '0')}</span>&nbsp;分钟</div>
          <button class="btn" style="border-radius:0 8px 8px 0;width:34px;padding:0" data-inc>${icon('plus')}</button></div>`;
        el.querySelector('[data-dec]').onclick = () => { total = Math.max(step, total - step); draw(); };
        el.querySelector('[data-inc]').onclick = () => { total += step; draw(); };
      };
      draw();
    });
  },

  init() {
    hydrateIcons();
    this.bindDropdowns();
    this.bindSegmented();
    this.bindSwitches();
    this.bindTabs();
    this.bindOptionCards();
    this.bindDateTimePickers();
    this.bindDurations();
  },
};

/* 原型说明浮签：<div class="proto-note">…</div> 可折叠 */
document.addEventListener('DOMContentLoaded', () => {
  document.querySelectorAll('.proto-note').forEach((n) => {
    n.addEventListener('dblclick', () => n.classList.toggle('collapsed'));
  });
});
