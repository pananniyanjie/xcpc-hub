import test from 'node:test'
import assert from 'node:assert/strict'
import * as fs from 'node:fs'
import * as os from 'node:os'
import * as path from 'node:path'
import { createRequire } from 'node:module'

const require = createRequire(import.meta.url)
const { LocalConfigStore } = require('../dist-electron/main/local_config_store.js')

test('Offline-First Exam Continuity Invariant: local cache survives server outage and never locks active student', () => {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'xcpc-exam-test-'))
  const store = new LocalConfigStore(tmpDir)

  const sampleBundle = {
    offline_continuity_invariant: true,
    server_time_ms: 1764489600000,
    local_clock_offset_ms: 0,
    ntp_udp_addr: '127.0.0.1:1123',
    contest: {
      id: 'yuying2026',
      name: '正式赛',
      exam_mode: 'offline_ide',
      start_time: '2026-11-30T13:00:00.000+08:00',
      duration_sec: 14400,
      freeze_duration_sec: 3600,
      exam_stage: 'COUNTDOWN_LOCKED',
      banner_url: '',
      statement_pdf_url: '',
      notice_markdown: 'rules',
      verify_fields: ['student_no']
    },
    seat_binding: {
      seat_id: 'seat_302_001',
      seat_code: '302-001',
      room_id: 'room_302',
      room_name: '302',
      team_id: 'T001',
      team_name: '陈旌',
      organization: '育英',
      class_name: '25信安',
      checkin_stage: 'COUNTDOWN_LOCKED',
      oj_username: 'team001'
    },
    device_screen_qr: 'XCPC1:DEV:2026:pc01:AAAA:12345678',
    security_policy: { contest_id: 'yuying2026', room_id: 'room_302', rules: [] }
  }

  store.saveBootstrap(sampleBundle)
  const loaded = store.loadBootstrap()
  assert.ok(loaded)
  assert.equal(loaded.seat_binding.seat_code, '302-001')

  // Active RUNNING student stays RUNNING even if central server crashes
  assert.equal(store.resolveResilientStage('RUNNING', loaded, Date.now()), 'RUNNING')

  // Checked-in student in COUNTDOWN_LOCKED auto-unlocks at start_time even if central server is temporarily unreachable
  const afterStartMs = Date.parse('2026-11-30T13:00:05.000+08:00')
  assert.equal(store.resolveResilientStage('COUNTDOWN_LOCKED', loaded, afterStartMs), 'RUNNING')

  // Offline events queue & drain cleanly upon reconnect
  store.appendOfflineEvent({ type: 'WATCH_EVENT', detail: 'cmd.exe' })
  const drained = store.drainOfflineEvents()
  assert.equal(drained.length, 1)
  assert.equal(drained[0].type, 'WATCH_EVENT')
})
