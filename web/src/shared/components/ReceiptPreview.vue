<script setup lang="ts">
import { computed } from 'vue'
import type { ReceiptTemplate } from '@xcpc/shared'

const props = withDefaults(
  defineProps<{
    template: ReceiptTemplate
    sampleSeat?: string
    sampleRoom?: string
    sampleProblem?: string
    sampleColor?: string
    sampleTeam?: string
    sampleOrg?: string
    sampleCode?: string
    isFirstBlood?: boolean
  }>(),
  {
    sampleSeat: 'A302-018',
    sampleRoom: '实训楼 302 机房',
    sampleProblem: 'B (蓝色)',
    sampleColor: '#3B82F6',
    sampleTeam: 'AC自动机不自动',
    sampleOrg: '示范理工大学',
    sampleCode: 'XCPC1|BAL|demo2026|bal_8f92a1|17960300|9F2E1D8A',
    isFirstBlood: true,
  }
)

const paperPx = computed(() => (props.template.paper_width_mm >= 80 ? 330 : 252))

const qrCells = computed(() => {
  const N = 17
  const cells: Array<{ x: number; y: number }> = []
  let h = 2166136261
  for (let i = 0; i < props.sampleCode.length; i++) {
    h ^= props.sampleCode.charCodeAt(i)
    h = Math.imul(h, 16777619)
  }
  const isFinder = (r: number, c: number) => {
    const inBox = (br: number, bc: number) => r >= br && r < br + 5 && c >= bc && c < bc + 5
    return inBox(0, 0) || inBox(0, N - 5) || inBox(N - 5, 0)
  }
  for (let r = 0; r < N; r++) {
    for (let c = 0; c < N; c++) {
      if (isFinder(r, c)) {
        const lr = r >= N - 5 ? r - (N - 5) : r
        const lc = c >= N - 5 ? c - (N - 5) : c
        if (lr === 0 || lr === 4 || lc === 0 || lc === 4 || (lr === 2 && lc === 2)) {
          cells.push({ x: c, y: r })
        }
      } else {
        const bit = ((h >>> ((r * N + c) % 24)) ^ (r * 7 + c * 13)) & 1
        if (bit === 1) cells.push({ x: c, y: r })
      }
    }
  }
  return cells
})

const barcodeBars = computed(() => {
  const bars: Array<{ x: number; w: number }> = []
  let x = 4
  for (let i = 0; i < 34; i++) {
    const code = props.sampleCode.charCodeAt(i % props.sampleCode.length)
    const w = (code + i) % 3 === 0 ? 3.2 : 1.6
    bars.push({ x, w })
    x += w + ((code + i) % 2 === 0 ? 1.8 : 2.8)
  }
  return { bars, totalW: x + 4 }
})
</script>

<template>
  <div class="thermal-stage">
    <div class="thermal-paper" :style="{ width: `${paperPx}px` }">
      <div class="serrated-top"></div>
      <div class="receipt-body mono">
        <div class="rc-title">{{ template.header_title || 'XCPC 气球派发单' }}</div>
        <div class="rc-sub">{{ template.sub_title || '请核对机房与座位号准确派送' }}</div>
        <div class="rc-divider">--------------------------------</div>

        <div v-if="template.show_first_blood && isFirstBlood" class="rc-fb">
          ★ FIRST BLOOD 全场首杀 ★
        </div>

        <div class="rc-room">{{ sampleRoom }}</div>
        <div
          class="rc-seat"
          :style="{
            fontSize: `${Math.min(42, 16 + (template.seat_font_scale || 2) * 6)}px`,
          }"
        >
          [ {{ sampleSeat }} ]
        </div>

        <div class="rc-prob-row">
          <span>题号 / 气球色：</span>
          <strong>{{ sampleProblem }}</strong>
        </div>

        <template v-if="template.show_org_and_team">
          <div class="rc-kv">学校：{{ sampleOrg }}</div>
          <div class="rc-kv">队伍：{{ sampleTeam }}</div>
        </template>

        <div class="rc-divider">--------------------------------</div>

        <div v-if="template.show_qrcode" class="rc-qr-box">
          <svg viewBox="0 0 19 19" width="108" height="108">
            <rect width="19" height="19" fill="#fff" />
            <rect
              v-for="(cell, i) in qrCells"
              :key="i"
              :x="cell.x + 1"
              :y="cell.y + 1"
              width="0.95"
              height="0.95"
              fill="#000"
            />
          </svg>
          <div class="rc-code-caption">XCPC1 签名二维码</div>
        </div>

        <div v-if="template.show_barcode" class="rc-barcode-box">
          <svg :viewBox="`0 0 ${barcodeBars.totalW} 34`" width="92%" height="36">
            <rect
              v-for="(b, idx) in barcodeBars.bars"
              :key="idx"
              :x="b.x"
              y="2"
              :width="b.w"
              height="30"
              fill="#000"
            />
          </svg>
          <div class="rc-code-raw">{{ sampleCode.slice(0, 28) }}...</div>
        </div>

        <div class="rc-footer">{{ template.footer_text }}</div>
        <div class="rc-spec">{{ template.paper_width_mm }}mm ESC/POS 热敏实时仿真</div>
      </div>
      <div class="serrated-bottom"></div>
    </div>
  </div>
</template>

<style scoped>
.thermal-stage {
  background: #1e293b;
  border-radius: var(--radius-md);
  padding: 20px 12px;
  display: flex;
  justify-content: center;
  align-items: flex-start;
}

.thermal-paper {
  background: #fffef9;
  color: #111827;
  box-shadow: 0 12px 28px rgba(0, 0, 0, 0.45);
  transition: width 0.2s ease;
}

.serrated-top,
.serrated-bottom {
  height: 8px;
  background: radial-gradient(circle, transparent 4px, #fffef9 4.5px);
  background-size: 12px 12px;
}
.serrated-top {
  background-position: 0 -6px;
}
.serrated-bottom {
  background-position: 0 6px;
}

.receipt-body {
  padding: 12px 14px;
  font-size: 12px;
  line-height: 1.45;
  text-align: center;
}

.rc-title {
  font-size: 16px;
  font-weight: 900;
  letter-spacing: 0.04em;
}

.rc-sub {
  font-size: 11px;
  color: #374151;
  margin-top: 2px;
}

.rc-divider {
  overflow: hidden;
  white-space: nowrap;
  color: #6b7280;
  margin: 6px 0;
}

.rc-fb {
  background: #111827;
  color: #ffffff;
  font-weight: 900;
  padding: 4px 6px;
  margin: 6px 0;
  letter-spacing: 0.05em;
}

.rc-room {
  font-weight: 700;
  font-size: 13px;
  margin-top: 4px;
}

.rc-seat {
  font-weight: 900;
  line-height: 1.15;
  margin: 4px 0 8px;
  letter-spacing: 0.02em;
}

.rc-prob-row {
  font-size: 13px;
  margin-bottom: 4px;
}

.rc-kv {
  text-align: left;
  font-size: 11.5px;
}

.rc-qr-box {
  display: flex;
  flex-direction: column;
  align-items: center;
  margin: 8px 0;
}

.rc-code-caption,
.rc-code-raw {
  font-size: 10px;
  color: #4b5563;
}

.rc-barcode-box {
  margin: 6px 0;
}

.rc-footer {
  margin-top: 8px;
  font-size: 11px;
  font-weight: 700;
}

.rc-spec {
  margin-top: 4px;
  font-size: 10px;
  color: #6b7280;
}
</style>
