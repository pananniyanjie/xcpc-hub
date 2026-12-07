<script setup lang="ts">
import { computed } from 'vue'
import { useTerms } from '@/app/i18n/useTerms'

/**
 * 竞赛档案内容（公开档案页与后台“竞赛档案”实时预览共用）。
 * 数据来自 /public/archive/{slug} 或 /contests/{cid}/archive/preview，后端已按“公开内容”与隐私设置裁剪，
 * 这里只负责展示：没有返回的板块不显示。
 */
interface Team { team_id: string; name: string; org: string; members?: string[] }
interface ArchiveData {
  participation_mode?: string
  contest_name?: string; organizer?: string; location?: string; start_time?: string; org_count?: number; team_count?: number
  scoreboard?: { rank: number; team_id: string; team_name: string; org: string; solved: number; penalty: number; members?: string[] }[]
  awards?: { id: string; citation: string; tier: string; teams: Team[] }[]
  problems?: { id: string; label: string; name: string; rgb: string; solved_teams?: number; submissions?: number }[]
  statement_pdf_url?: string
  photos?: { id: string; team_id: string; team_name: string; photo_url: string }[]
  albums?: { id: string; name: string; photos: { id: string; photo_url: string }[] }[]
  report_markdown?: string
  verify?: boolean
}
const props = defineProps<{ data: ArchiveData; compact?: boolean; allowTakedown?: boolean }>()
const emit = defineEmits<{ (e: 'takedown', photoId: string): void }>()

const { terms } = useTerms(() => props.data?.participation_mode)
const d = computed(() => props.data)
const dateText = computed(() => {
  const t = d.value.start_time
  if (!t) return ''
  const dt = new Date(t)
  return isNaN(dt.getTime()) ? t : `${dt.getFullYear()} 年 ${dt.getMonth() + 1} 月 ${dt.getDate()} 日`
})
const heroLine = computed(() =>
  [dateText.value, d.value.location, d.value.organizer, d.value.org_count ? `${d.value.org_count} 个单位` : '', d.value.team_count ? terms.value.entryCount(d.value.team_count) : '']
    .filter(Boolean).join(' · '))
const board = computed(() => (props.compact ? (d.value.scoreboard || []).slice(0, 5) : d.value.scoreboard || []))
const awardSummary = computed(() => {
  const m = new Map<string, number>()
  for (const a of d.value.awards || []) m.set(a.citation, (m.get(a.citation) || 0) + (a.teams?.length || 0))
  return [...m.entries()]
})
const awardGroups = computed(() => {
  const m = new Map<string, Team[]>()
  for (const a of d.value.awards || []) m.set(a.citation, [...(m.get(a.citation) || []), ...(a.teams || [])])
  return [...m.entries()]
})
const maxSolved = computed(() => Math.max(1, ...(d.value.problems || []).map((p) => p.solved_teams || 0)))
const hasStats = computed(() => (d.value.problems || []).some((p) => p.solved_teams !== undefined))
const photos = computed(() => (props.compact ? (d.value.photos || []).slice(0, 8) : d.value.photos || []))
</script>

<template>
  <div class="av" :class="{ compact }">
    <div class="hero">
      <b>{{ d.contest_name || '竞赛档案' }}</b>
      <span v-if="heroLine">{{ heroLine }}</span>
    </div>

    <section v-if="d.scoreboard" class="sec">
      <h5>终榜</h5>
      <div v-if="!board.length" class="muted">暂无成绩</div>
      <div v-for="r in board" :key="r.team_id" class="row-l">
        <span class="num rk">{{ r.rank }}</span>
        <span class="grow">{{ r.team_name }}<template v-if="r.org"> · {{ r.org }}</template></span>
        <span v-if="r.members?.length" class="pn">{{ r.members.join(' ') }}</span>
        <span class="num">{{ r.solved }}</span>
        <span v-if="!compact" class="num muted">{{ r.penalty }}</span>
      </div>
      <div v-if="compact && (d.scoreboard?.length || 0) > board.length" class="muted more">… 共 {{ terms.entryCount(d.scoreboard?.length || 0) }}</div>
    </section>

    <section v-if="d.awards" class="sec">
      <h5>获奖名单</h5>
      <div v-if="!d.awards.length" class="muted">评奖结果尚未发布</div>
      <div v-else-if="compact" class="muted">{{ awardSummary.map(([c, n]) => `${c} ${n}`).join(' · ') }}</div>
      <template v-else>
        <div v-for="[c, teams] in awardGroups" :key="c" class="aw">
          <div class="aw-h">{{ c }}<span class="muted">{{ teams.length }} 支</span></div>
          <div v-for="t in teams" :key="c + t.team_id" class="row-l">
            <span class="grow">{{ t.name }}<template v-if="t.org"> · {{ t.org }}</template></span>
            <span v-if="t.members?.length" class="pn">{{ t.members.join(' ') }}</span>
          </div>
        </div>
      </template>
    </section>

    <section v-if="d.problems" class="sec">
      <h5>题目</h5>
      <div v-if="!d.problems.length" class="muted">暂无题目</div>
      <div v-else-if="compact && !hasStats" class="muted">{{ d.problems[0].label }}–{{ d.problems[d.problems.length - 1].label }} 共 {{ d.problems.length }} 题{{ d.statement_pdf_url ? ' · 题面 PDF' : '' }}</div>
      <template v-else>
        <div v-for="p in d.problems" :key="p.id" class="prob">
          <span class="lbl" :style="{ background: p.rgb || 'var(--gray-300)' }">{{ p.label }}</span>
          <span class="pname">{{ p.name }}</span>
          <template v-if="p.solved_teams !== undefined">
            <span class="bar"><i :style="{ width: (p.solved_teams / maxSolved) * 100 + '%' }" /></span>
            <span class="num muted">{{ p.solved_teams }} {{ terms.short }}通过 / {{ p.submissions }} 次提交</span>
          </template>
        </div>
        <a v-if="d.statement_pdf_url" :href="d.statement_pdf_url" target="_blank" rel="noopener" class="link">下载题面 PDF</a>
      </template>
    </section>

    <section v-if="d.photos" class="sec">
      <h5>获奖照片</h5>
      <div v-if="!photos.length" class="muted">暂无公开照片</div>
      <div class="pgrid">
        <figure v-for="ph in photos" :key="ph.id" class="ph">
          <img :src="ph.photo_url" alt="" loading="lazy" />
          <figcaption v-if="!compact">{{ ph.team_name }}</figcaption>
          <button v-if="allowTakedown" type="button" class="td" @click="emit('takedown', ph.id)">申请撤图</button>
        </figure>
      </div>
    </section>

    <section v-if="d.albums" class="sec">
      <h5>活动相册</h5>
      <div v-if="!d.albums.length" class="muted">暂无公开相册</div>
      <div v-for="a in d.albums" :key="a.id" class="album">
        <div class="aw-h">{{ a.name }}<span class="muted">{{ a.photos.length }} 张</span></div>
        <div class="pgrid">
          <figure v-for="ph in compact ? a.photos.slice(0, 4) : a.photos" :key="ph.id" class="ph">
            <img :src="ph.photo_url" alt="" loading="lazy" />
            <button v-if="allowTakedown" type="button" class="td" @click="emit('takedown', ph.id)">申请撤图</button>
          </figure>
        </div>
      </div>
    </section>

    <section v-if="d.report_markdown !== undefined" class="sec">
      <h5>赛事报告</h5>
      <div v-if="!d.report_markdown" class="muted">（尚未填写）</div>
      <div v-else class="report">{{ d.report_markdown }}</div>
    </section>

    <section v-if="d.verify" class="sec">
      <h5>证书核验</h5>
      <RouterLink to="/verify" class="link">输入证书编号核验 →</RouterLink>
    </section>
  </div>
</template>

<style scoped>
.av { font-size: 14px; color: var(--text-1); }
.av.compact { font-size: 12px; }
.hero { border-radius: 10px; padding: 22px; color: #fff; background: linear-gradient(135deg, #1c48b0, #3370ff); display: flex; flex-direction: column; gap: 6px; }
.hero b { font-size: 22px; }
.compact .hero { padding: 16px; border-radius: 8px; }
.compact .hero b { font-size: 16px; }
.sec { margin-top: 20px; }
.compact .sec { margin-top: 12px; }
.sec h5 { margin: 0 0 8px; font-size: 16px; font-weight: 600; }
.compact .sec h5 { font-size: 12px; margin-bottom: 6px; }
.row-l { display: flex; gap: 10px; padding: 6px 0; border-bottom: 1px solid var(--gray-100); align-items: baseline; }
.compact .row-l { padding: 4px 0; gap: 8px; }
.rk { width: 28px; color: var(--text-3); }
.grow { flex: 1; min-width: 0; }
.pn { color: var(--text-3); }
.muted { color: var(--text-3); }
.more { margin-top: 4px; }
.num { font-family: var(--font-num); font-variant-numeric: tabular-nums; }
.aw { margin-bottom: 12px; }
.aw-h { font-weight: 600; display: flex; gap: 8px; align-items: baseline; margin: 6px 0 2px; }
.prob { display: grid; grid-template-columns: 28px minmax(0, 180px) 1fr auto; gap: 10px; align-items: center; padding: 5px 0; }
.compact .prob { grid-template-columns: 22px minmax(0, 90px) 1fr auto; gap: 6px; padding: 2px 0; }
.lbl { width: 24px; height: 24px; border-radius: 6px; display: grid; place-items: center; color: #fff; font-weight: 700; font-size: 12px; text-shadow: 0 0 2px rgba(0, 0, 0, 0.4); }
.compact .lbl { width: 20px; height: 20px; font-size: 11px; }
.pname { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.bar { height: 8px; background: var(--gray-100); border-radius: 999px; overflow: hidden; }
.bar i { display: block; height: 100%; background: var(--brand-500); }
.pgrid { display: grid; grid-template-columns: repeat(auto-fill, minmax(200px, 1fr)); gap: 10px; }
.compact .pgrid { grid-template-columns: repeat(4, 1fr); gap: 4px; }
.ph { position: relative; margin: 0; border-radius: 8px; overflow: hidden; background: var(--gray-100); }
.ph img { width: 100%; aspect-ratio: 16 / 9; object-fit: cover; display: block; }
.ph figcaption { padding: 6px 8px; font-size: 12px; color: var(--text-2); }
.compact .ph { border-radius: 4px; }
.td { position: absolute; right: 6px; top: 6px; padding: 3px 8px; border-radius: 6px; border: 0; background: rgba(15, 23, 42, 0.72); color: #fff; font-size: 11px; cursor: pointer; }
.album { margin-bottom: 10px; }
.report { white-space: pre-wrap; line-height: 1.7; color: var(--text-2); }
.link { color: var(--brand-600); }
</style>
