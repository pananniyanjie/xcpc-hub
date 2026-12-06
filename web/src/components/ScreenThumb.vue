<script setup lang="ts">
/**
 * 大屏画面示意缩略图（原型 console-screens.html .scr）：只表示“哪种画面”，不展示榜单数据；
 * 素材类画面显示真实素材（图片 / 视频首帧 / 公告文字）。
 */
import { computed } from 'vue'

export interface ThumbAsset { id: string; kind: string; name: string; url: string; text: string }
const props = defineProps<{
  scene?: string
  asset?: ThumbAsset | null
  insert?: { mode: string; asset: ThumbAsset } | null
  emergency?: string
  title?: string
}>()

const NAMES: Record<string, string> = {
  seat_map: '寻座地图', countdown: '开赛倒计时', idle: '待机画面', scoreboard: '实时榜单', frozen: '封榜画面', fb_wall: '一血墙', stats: '题目统计',
  notice: '公告', sponsor: '赞助商墙', asset: '素材', resolver: '滚榜揭晓', ceremony: '颁奖典礼', command: '指挥大屏', external_resolver: '外部滚榜',
}
const name = computed(() => NAMES[props.scene || ''] || '未选择')
const BARS = [80, 62, 45, 30, 70, 20, 12, 55, 8, 35, 4]
</script>

<template>
  <div class="scr">
    <template v-if="scene === 'asset' && asset">
      <video v-if="asset.kind === 'video'" :src="asset.url" muted preload="metadata" class="media" />
      <div v-else-if="asset.kind === 'notice'" class="in center"><div class="big txt">{{ asset.text }}</div></div>
      <img v-else :src="asset.url" :alt="asset.name" class="media" />
      <div class="corner">{{ asset.name }}</div>
    </template>
    <div v-else-if="scene === 'scoreboard' || scene === 'frozen' || scene === 'resolver'" class="in">
      <div class="t">{{ title || name }}</div>
      <div class="rows"><i /><i /><i /><i /><i /><i /></div>
      <div v-if="scene === 'frozen'" class="corner r frz">已封榜</div>
    </div>
    <div v-else-if="scene === 'countdown' || scene === 'idle'" class="in center"><div class="t">距离开赛</div><div class="big cd">00:00</div></div>
    <div v-else-if="scene === 'seat_map'" class="in"><div class="t">寻座</div><div class="cells c8"><i v-for="i in 32" :key="i" /></div></div>
    <div v-else-if="scene === 'balloon_map'" class="in"><div class="t">机位气球图</div><div class="cells c8 bal"><i v-for="i in 32" :key="i" /></div></div>
    <div v-else-if="scene === 'fb_wall'" class="in"><div class="t">一血</div><div class="cells gold"><i v-for="i in 11" :key="i" /></div></div>
    <div v-else-if="scene === 'stats'" class="in"><div class="t">题目通过统计</div><div class="bars"><i v-for="(h, i) in BARS" :key="i" :style="{ height: `${h}%` }" /></div></div>
    <div v-else-if="scene === 'notice'" class="in center"><div class="t">公告</div><div class="big txt">{{ asset?.kind === 'notice' ? asset.text : '赛场公告' }}</div></div>
    <div v-else-if="scene === 'sponsor'" class="in"><div class="t">感谢以下单位支持</div><div class="logos"><i class="lg" /><i class="lg" /><i /><i /><i /><i /></div></div>
    <div v-else-if="scene === 'ceremony'" class="in center"><div class="big txt">颁奖典礼</div></div>
    <div v-else-if="scene === 'command'" class="in"><div class="t">指挥大屏 · 内部</div><div class="cells c10"><i v-for="i in 30" :key="i" /></div></div>
    <div v-else class="in center"><div class="t">{{ name }}</div></div>

    <div v-if="insert?.mode === 'full'" class="ov">
      <video v-if="insert.asset.kind === 'video'" :src="insert.asset.url" muted preload="metadata" class="media" />
      <div v-else-if="insert.asset.kind === 'notice'" class="in center"><div class="big txt">{{ insert.asset.text }}</div></div>
      <img v-else :src="insert.asset.url" :alt="insert.asset.name" class="media" />
    </div>
    <div v-else-if="insert?.mode === 'pip'" class="pip">
      <video v-if="insert.asset.kind === 'video'" :src="insert.asset.url" muted preload="metadata" class="media" />
      <div v-else-if="insert.asset.kind === 'notice'" class="in center"><div class="t">{{ insert.asset.text }}</div></div>
      <img v-else :src="insert.asset.url" :alt="insert.asset.name" class="media" />
    </div>
    <div v-else-if="insert?.mode === 'ticker'" class="ticker">{{ insert.asset.text }}</div>
    <div v-if="emergency" class="emg"><div class="h">紧急广播</div><div class="p">{{ emergency }}</div></div>
  </div>
</template>

<style scoped>
.scr { position: relative; aspect-ratio: 16 / 9; background: radial-gradient(circle at 50% 0%, #0d2a5c 0%, #030a1a 70%); color: #e6f1ff; overflow: hidden; container-type: inline-size; }
.scr::before { content: ""; position: absolute; inset: 0; background-image: linear-gradient(rgba(56, 139, 253, 0.07) 1px, transparent 1px), linear-gradient(90deg, rgba(56, 139, 253, 0.07) 1px, transparent 1px); background-size: 7% 12%; }
.in { position: absolute; inset: 6%; display: flex; flex-direction: column; }
.in.center { align-items: center; justify-content: center; text-align: center; }
.t { font-size: clamp(7px, 4.6cqw, 15px); color: #8fa8d0; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; max-width: 100%; }
.big { font-family: var(--font-num); font-weight: 700; color: #fff; text-shadow: 0 0 18px rgba(0, 210, 255, 0.55); }
.big.cd { font-size: clamp(14px, 14cqw, 52px); }
.big.txt { font-size: clamp(8px, 6cqw, 24px); margin-top: 3%; line-height: 1.3; display: -webkit-box; -webkit-line-clamp: 3; line-clamp: 3; -webkit-box-orient: vertical; overflow: hidden; }
.rows { display: flex; flex-direction: column; gap: 4%; margin-top: 4%; flex: 1; }
.rows i { display: block; height: 9%; border-radius: 3px; background: linear-gradient(90deg, rgba(30, 144, 255, 0.35), rgba(30, 144, 255, 0.08)); }
.rows i:nth-child(1) { background: linear-gradient(90deg, rgba(253, 176, 34, 0.5), rgba(253, 176, 34, 0.1)); }
.rows i:nth-child(2) { background: linear-gradient(90deg, rgba(208, 213, 221, 0.45), rgba(208, 213, 221, 0.08)); }
.rows i:nth-child(3) { background: linear-gradient(90deg, rgba(221, 138, 84, 0.45), rgba(221, 138, 84, 0.08)); }
.cells { display: grid; grid-template-columns: repeat(11, 1fr); gap: 3%; margin-top: 5%; }
.cells.c8 { grid-template-columns: repeat(8, 1fr); }
.cells.c10 { grid-template-columns: repeat(10, 1fr); }
.cells i { aspect-ratio: 1; border-radius: 3px; background: rgba(30, 144, 255, 0.33); }
.cells.gold i { background: rgba(253, 176, 34, 0.55); }
.cells.bal i { border-radius: 50% 50% 46% 46%; }
.cells.bal i:nth-child(3n) { background: rgba(34, 227, 154, 0.6); }
.cells.bal i:nth-child(5n) { background: rgba(244, 63, 94, 0.55); }
.bars { display: flex; align-items: flex-end; gap: 4%; height: 60%; margin-top: 6%; }
.bars i { flex: 1; background: linear-gradient(0deg, #1e90ff, #00d2ff); border-radius: 2px; }
.logos { display: grid; grid-template-columns: repeat(4, 1fr); gap: 6%; margin-top: 6%; }
.logos i { aspect-ratio: 2 / 1; border-radius: 6px; background: rgba(255, 255, 255, 0.12); border: 1px solid rgba(255, 255, 255, 0.18); }
.logos i.lg { grid-column: span 2; background: rgba(255, 255, 255, 0.2); }
.media { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; }
.corner { position: absolute; left: 3%; bottom: 4%; font-size: clamp(7px, 3.6cqw, 12px); color: #fff; text-shadow: 0 1px 3px #000; z-index: 1; }
.corner.r { left: auto; right: 3%; top: 4%; bottom: auto; }
.corner.frz { color: #7cd4fd; }
.ov { position: absolute; inset: 0; z-index: 2; background: #030a1a; }
.pip { position: absolute; right: 4%; bottom: 6%; width: 30%; aspect-ratio: 16 / 9; border-radius: 6px; overflow: hidden; border: 2px solid rgba(255, 255, 255, 0.6); z-index: 2; background: #030a1a; }
.ticker { position: absolute; left: 0; right: 0; bottom: 0; height: 11%; background: rgba(240, 144, 9, 0.9); color: #fff; font-size: clamp(7px, 3.4cqw, 12px); display: flex; align-items: center; padding: 0 3%; z-index: 2; white-space: nowrap; overflow: hidden; }
.emg { position: absolute; inset: 0; background: rgba(180, 35, 24, 0.94); display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 4%; text-align: center; padding: 8%; z-index: 3; }
.emg .h { font-size: clamp(10px, 7cqw, 26px); font-weight: 700; color: #fff; }
.emg .p { font-size: clamp(8px, 4cqw, 14px); color: #fee4e2; display: -webkit-box; -webkit-line-clamp: 3; line-clamp: 3; -webkit-box-orient: vertical; overflow: hidden; }
</style>
