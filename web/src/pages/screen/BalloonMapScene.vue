<script setup lang="ts">
/**
 * 大屏“机位气球图”场景：按机房平面图摆放已排座的队伍，机位上挂着已通过题目的气球。
 * 每次有新的公开评测：通过 → 气球充气后升空并放小烟花；未通过 → 气球充气后胀破。
 * 数据来自 GET /api/v1/contests/{cid}/screen/balloon-map（公众视角）。多个机房时每 25 秒轮换，可用 ?room= 固定。
 */
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { api } from '@/app/api/client'
import RoomMap from '@/components/RoomMap.vue'
import type { RoomMapElement } from '@/app/stores/contest'

interface Prob { id: string; label: string; rgb: string }
interface Seat { id: string; seat_code: string; pos_x: number; pos_y: number; team_id: string; team_name: string; org: string; solved: string[]; pending: number }
interface Room { id: string; name: string; vector_elements: RoomMapElement[] | null; seats: Seat[] }
interface Ev { id: string; team_id: string; problem_id: string; verdict: 'AC' | 'REJECT' | 'PENDING'; sec: number }
interface Anim { key: string; kind: 'ac' | 'burst'; color: string; label: string }

const props = defineProps<{ cid: string; enabled?: boolean; src?: string }>()
const route = useRoute()

const problems = ref<Prob[]>([])
const rooms = ref<Room[]>([])
const frozen = ref(false)
const roomIdx = ref(0)
const anims = ref<Record<string, Anim[]>>({})
const flash = ref<{ text: string; color: string; key: number } | null>(null)
const probById = computed(() => new Map(problems.value.map((p) => [p.id, p])))
const fixedRoom = computed(() => (typeof route.query.room === 'string' ? route.query.room : ''))
const room = computed<Room | null>(() => {
  if (!rooms.value.length) return null
  if (fixedRoom.value) return rooms.value.find((r) => r.id === fixedRoom.value || r.name === fixedRoom.value) || rooms.value[0]
  return rooms.value[roomIdx.value % rooms.value.length]
})
const roomOfTeam = computed(() => {
  const m = new Map<string, number>()
  rooms.value.forEach((r, i) => r.seats.forEach((s) => m.set(s.team_id, i)))
  return m
})
const teamName = computed(() => {
  const m = new Map<string, Seat>()
  for (const r of rooms.value) for (const s of r.seats) m.set(s.team_id, s)
  return m
})

let seen: Set<string> | null = null
let animSeq = 0
function play(ev: Ev) {
  const p = probById.value.get(ev.problem_id)
  const a: Anim = { key: `${ev.id}-${++animSeq}`, kind: ev.verdict === 'AC' ? 'ac' : 'burst', color: p?.rgb || '#38bdf8', label: p?.label || '' }
  const list = anims.value[ev.team_id] || []
  anims.value = { ...anims.value, [ev.team_id]: [...list.slice(-2), a] }
  window.setTimeout(() => {
    const cur = anims.value[ev.team_id] || []
    anims.value = { ...anims.value, [ev.team_id]: cur.filter((x) => x.key !== a.key) }
  }, 3200)
}

async function load() {
  if (!props.cid) return
  try {
    const r = await api.get<{ problems: Prob[]; rooms: Room[]; events: Ev[]; frozen: boolean }>(`/api/v1/contests/${encodeURIComponent(props.cid)}/screen/balloon-map${props.src ? `?src=${encodeURIComponent(props.src)}` : ''}`)
    problems.value = r.problems || []
    rooms.value = r.rooms || []
    frozen.value = !!r.frozen
    const evs = (r.events || []).filter((e) => e.verdict !== 'PENDING')
    if (seen) {
      const fresh = evs.filter((e) => !seen!.has(e.id)).slice(-30)
      if (fresh.length && props.enabled !== false) {
        // 有动画的机房若不在当前画面，切过去（未固定机房时）
        const last = fresh[fresh.length - 1]
        const ri = roomOfTeam.value.get(last.team_id)
        if (!fixedRoom.value && ri !== undefined && fresh.every((e) => roomOfTeam.value.get(e.team_id) !== roomIdx.value % Math.max(1, rooms.value.length))) {
          roomIdx.value = ri
          lastSwitch = Date.now()
        }
        fresh.forEach((e, i) => window.setTimeout(() => play(e), i * 260))
        const ac = fresh.filter((e) => e.verdict === 'AC')
        if (ac.length) {
          const e = ac[ac.length - 1]
          const p = probById.value.get(e.problem_id)
          flash.value = { text: `${teamName.value.get(e.team_id)?.team_name || ''} 通过 ${p?.label || ''} 题`, color: p?.rgb || '#22e39a', key: Date.now() }
        }
      }
    }
    seen = new Set(evs.map((e) => e.id))
  } catch {
    // 保留上一帧
  }
}

let poll: ReturnType<typeof setInterval> | null = null
let rot: ReturnType<typeof setInterval> | null = null
let lastSwitch = 0
watch(() => [props.cid, props.src], () => { seen = null; anims.value = {}; load() })
onMounted(() => {
  load()
  poll = setInterval(load, 3000)
  rot = setInterval(() => {
    if (rooms.value.length > 1 && Date.now() - lastSwitch > 20000) { roomIdx.value++; lastSwitch = Date.now() }
  }, 5000)
})
onBeforeUnmount(() => { if (poll) clearInterval(poll); if (rot) clearInterval(rot) })

const SPARKS = Array.from({ length: 14 }, (_, i) => i)
const balloonsOf = (s: Seat) => s.solved.map((id) => probById.value.get(id)).filter(Boolean) as Prob[]
</script>

<template>
  <div class="bm">
    <div class="bm-head">
      <div class="ptitle">机位气球图<small>{{ room ? room.name : '暂无已排座的机房' }}<template v-if="frozen"> · 已封榜，封榜后的评测不显示</template></small></div>
      <div v-if="rooms.length > 1" class="tabs">
        <span v-for="(r, i) in rooms" :key="r.id" :class="{ on: room?.id === r.id }" @click="roomIdx = i; lastSwitch = Date.now()">{{ r.name }}</span>
      </div>
    </div>
    <div class="bm-map">
      <RoomMap v-if="room" :key="room.id" :seats="room.seats" :elements="room.vector_elements || []" :key-of="(s: Seat) => s.id" :height="760" :max-scale="2.2" :seat-w="96" :seat-h="60" dark>
        <template #default="{ seat }">
          <div class="st" :class="{ hot: (anims[seat.team_id] || []).length }">
            <div class="code">{{ seat.seat_code }}</div>
            <div class="nm">{{ seat.team_name }}</div>
            <div class="bal-row">
              <i v-for="p in balloonsOf(seat)" :key="p.id" :style="{ background: p.rgb }" :title="p.label">{{ p.label }}</i>
              <em v-if="seat.pending" class="pend">?</em>
            </div>
            <div v-for="a in anims[seat.team_id] || []" :key="a.key" class="fx" :class="a.kind" :style="{ '--c': a.color }">
              <div class="balloon"><span>{{ a.label }}</span><b class="string" /></div>
              <div v-if="a.kind === 'ac'" class="boom">
                <s v-for="n in SPARKS" :key="n" :style="{ '--a': `${(360 / SPARKS.length) * n}deg` }" />
              </div>
              <div v-else class="shards">
                <s v-for="n in 8" :key="n" :style="{ '--a': `${45 * n + 10}deg` }" />
              </div>
            </div>
          </div>
        </template>
      </RoomMap>
      <div v-else class="empty">排座完成后，这里按机房平面图显示各机位的气球</div>
    </div>
    <div class="legend">
      <span v-for="p in problems" :key="p.id"><i :style="{ background: p.rgb }" />{{ p.label }}</span>
      <span class="ml-auto hint"><i class="up" />通过：气球升空　<i class="pop" />未通过：气球胀破</span>
    </div>
    <Transition name="bm-flash">
      <div v-if="flash" :key="flash.key" class="flash" :style="{ '--c': flash.color }" @animationend="flash = null">{{ flash.text }}</div>
    </Transition>
  </div>
</template>

<style scoped>
.bm { position: relative; height: 100%; display: flex; flex-direction: column; gap: 14px; }
.bm-head { display: flex; align-items: center; gap: 20px; }
.ptitle { font-size: 30px; font-weight: 700; color: #e6f1ff; }
.ptitle small { margin-left: 16px; font-size: 18px; font-weight: 400; color: rgba(230, 241, 255, 0.6); }
.tabs { margin-left: auto; display: flex; gap: 8px; }
.tabs span { padding: 6px 16px; border-radius: 999px; border: 1px solid rgba(0, 210, 255, 0.25); color: rgba(230, 241, 255, 0.7); font-size: 18px; cursor: pointer; }
.tabs span.on { background: rgba(0, 210, 255, 0.18); color: #fff; border-color: rgba(0, 210, 255, 0.7); }
.bm-map { flex: 1; min-height: 0; border: 1px solid rgba(0, 210, 255, 0.18); border-radius: 14px; background: rgba(4, 14, 36, 0.55); padding: 28px 24px 12px; overflow: hidden; }
.empty { height: 100%; display: grid; place-items: center; font-size: 24px; color: rgba(230, 241, 255, 0.5); }
.st { position: relative; width: 100%; height: 100%; border-radius: 8px; background: rgba(15, 38, 80, 0.85); border: 1px solid rgba(64, 158, 255, 0.35); padding: 4px 6px; display: flex; flex-direction: column; gap: 1px; overflow: visible; transition: box-shadow 0.3s; }
.st.hot { box-shadow: 0 0 18px rgba(0, 210, 255, 0.55); border-color: rgba(0, 210, 255, 0.9); z-index: 5; }
.st .code { font-size: 11px; color: rgba(230, 241, 255, 0.55); font-variant-numeric: tabular-nums; }
.st .nm { font-size: 13px; font-weight: 600; color: #fff; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.bal-row { display: flex; flex-wrap: wrap; gap: 2px; margin-top: auto; }
.bal-row i { width: 13px; height: 15px; border-radius: 50% 50% 48% 48%; font-size: 8px; line-height: 15px; text-align: center; color: rgba(0, 0, 0, 0.65); font-style: normal; font-weight: 700; box-shadow: inset -2px -2px 0 rgba(0, 0, 0, 0.18); }
.bal-row .pend { font-style: normal; font-size: 11px; color: #fde68a; animation: pend 1.2s ease-in-out infinite; }
@keyframes pend { 50% { opacity: 0.3; } }

/* 动画：气球从机位中心充气 */
.fx { position: absolute; left: 50%; top: 10%; width: 0; height: 0; pointer-events: none; z-index: 20; }
.balloon { position: absolute; left: -22px; top: -54px; width: 44px; height: 54px; border-radius: 50% 50% 46% 46%; background: radial-gradient(circle at 32% 28%, rgba(255, 255, 255, 0.85), transparent 28%), var(--c); box-shadow: inset -6px -8px 0 rgba(0, 0, 0, 0.18), 0 0 24px var(--c); display: grid; place-items: center; transform-origin: 50% 100%; }
.balloon span { font-size: 20px; font-weight: 800; color: rgba(0, 0, 0, 0.7); }
.balloon .string { position: absolute; left: 50%; top: 100%; width: 2px; height: 26px; background: rgba(255, 255, 255, 0.6); }
.fx.ac .balloon { animation: inflate 0.7s cubic-bezier(.3, 1.6, .5, 1) both, rise 2.2s 0.8s ease-in forwards; }
@keyframes inflate { from { transform: scale(0.05); } to { transform: scale(1); } }
@keyframes rise { 0% { transform: translateY(0) rotate(0); } 30% { transform: translateY(-50px) rotate(-6deg); } 60% { transform: translateY(-100px) rotate(5deg); opacity: 1; } 100% { transform: translateY(-160px) rotate(-3deg); opacity: 0; } }
.boom { position: absolute; left: 0; top: -150px; }
.boom s { position: absolute; left: -3px; top: -3px; width: 6px; height: 6px; border-radius: 50%; background: var(--c); box-shadow: 0 0 10px var(--c), 0 0 4px #fff; opacity: 0; animation: spark 1.1s 2.2s ease-out forwards; }
.boom s:nth-child(odd) { background: #fff; }
@keyframes spark { 0% { opacity: 1; transform: rotate(var(--a)) translateX(0); } 70% { opacity: 1; } 100% { opacity: 0; transform: rotate(var(--a)) translateX(64px) translateY(14px); } }
.fx.burst .balloon { animation: inflate-bad 1.1s ease-out both, pop 0.18s 1.1s ease-out forwards; }
@keyframes inflate-bad { 0% { transform: scale(0.05); } 55% { transform: scale(1.05); } 70% { transform: scale(0.98, 1.06); } 85% { transform: scale(1.18, 1.1); } 100% { transform: scale(1.3); } }
@keyframes pop { to { transform: scale(1.7); opacity: 0; } }
.shards { position: absolute; left: 0; top: -28px; }
.shards s { position: absolute; width: 8px; height: 4px; background: var(--c); opacity: 0; animation: shard 0.6s 1.15s ease-out forwards; }
@keyframes shard { 0% { opacity: 1; transform: rotate(var(--a)) translateX(4px); } 100% { opacity: 0; transform: rotate(var(--a)) translateX(46px) rotate(120deg); } }

.legend { display: flex; flex-wrap: wrap; gap: 18px; align-items: center; font-size: 18px; color: rgba(230, 241, 255, 0.75); }
.legend i { display: inline-block; width: 16px; height: 19px; border-radius: 50% 50% 46% 46%; margin-right: 6px; vertical-align: -3px; }
.legend .hint { color: rgba(230, 241, 255, 0.5); font-size: 16px; }
.legend i.up { background: #22e39a; }
.legend i.pop { background: transparent; border: 2px dashed #f87171; }
.flash { position: absolute; left: 50%; bottom: 80px; transform: translateX(-50%); padding: 14px 36px; border-radius: 999px; background: rgba(4, 14, 36, 0.9); border: 2px solid var(--c); box-shadow: 0 0 40px var(--c); font-size: 30px; font-weight: 700; color: #fff; animation: flash 3.6s ease-out forwards; z-index: 30; white-space: nowrap; }
@keyframes flash { 0% { opacity: 0; transform: translate(-50%, 30px) scale(0.9); } 12% { opacity: 1; transform: translate(-50%, 0) scale(1.04); } 20% { transform: translate(-50%, 0); } 80% { opacity: 1; } 100% { opacity: 0; } }
</style>
