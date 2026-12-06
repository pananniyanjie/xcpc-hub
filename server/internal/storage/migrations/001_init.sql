-- XCPC-Hub Unified Multi-Contest Schema (SQLite WAL & PostgreSQL compatible)

CREATE TABLE IF NOT EXISTS contests (
    id TEXT PRIMARY KEY,
    short_code TEXT NOT NULL DEFAULT '',
    name TEXT NOT NULL,
    formal_name TEXT NOT NULL DEFAULT '',
    mode TEXT NOT NULL DEFAULT 'multi_school', -- 'school' | 'multi_school'
    exam_mode TEXT NOT NULL DEFAULT 'offline_ide', -- 'offline_ide' | 'web_locked'
    upstream_type TEXT NOT NULL DEFAULT 'manual', -- 'zjyycoj' | 'domjudge' | 'replay' | 'manual'
    upstream_config TEXT NOT NULL DEFAULT '{}',
    start_time TEXT NOT NULL DEFAULT '',
    duration_sec INTEGER NOT NULL DEFAULT 18000,
    freeze_duration_sec INTEGER NOT NULL DEFAULT 3600,
    penalty_minutes INTEGER NOT NULL DEFAULT 20,
    started_at TEXT DEFAULT NULL,
    frozen_at TEXT DEFAULT NULL,
    ended_at TEXT DEFAULT NULL,
    thawed_at TEXT DEFAULT NULL,
    finalized_at TEXT DEFAULT NULL,
    exam_stage TEXT NOT NULL DEFAULT 'PRE_LOCKED', -- PRE_LOCKED|ARRIVAL_CHECKIN|NOTICE_READING|IDENTITY_VERIFY|COUNTDOWN_LOCKED|RUNNING|PAUSED_LOCKED|ENDED_LOCKED|SEAT_REGISTRATION
    control_mode TEXT NOT NULL DEFAULT 'AUTO', -- FREE | AUTO | MANUAL
    balloon_signoff_mode TEXT NOT NULL DEFAULT 'MANUAL_SIGN', -- 'MANUAL_SIGN' | 'AUTO_SIGN_ON_PRINT'
    balloon_print_paused INTEGER NOT NULL DEFAULT 0,
    code_print_paused INTEGER NOT NULL DEFAULT 0,
    code_print_max_pages INTEGER NOT NULL DEFAULT 50,
    code_print_cooldown_sec INTEGER NOT NULL DEFAULT 60,
    notice_markdown TEXT NOT NULL DEFAULT '1. 请核对屏幕显示的机位号与本人信息。\n2. 比赛期间严禁使用即时通讯工具、AI 辅助工具及外接存储设备。\n3. 遇到硬件故障请点击顶栏【呼叫巡考】或亮出屏幕二维码由工作人员协助热换座。',
    verify_fields TEXT NOT NULL DEFAULT '["student_no","name"]',
    locale_template TEXT NOT NULL DEFAULT '{}',
    banner_url TEXT NOT NULL DEFAULT '',
    statement_pdf_url TEXT NOT NULL DEFAULT '',
    resolver_visual_mode TEXT NOT NULL DEFAULT 'BADGE_AND_PHOTO', -- ORG_LOGO | TEAM_AVATAR | SITE_PHOTO | BADGE_AND_PHOTO
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS organizations (
    id TEXT NOT NULL,
    contest_id TEXT NOT NULL,
    icpc_id TEXT NOT NULL DEFAULT '',
    name TEXT NOT NULL,
    formal_name TEXT NOT NULL DEFAULT '',
    short_name TEXT NOT NULL DEFAULT '',
    category TEXT NOT NULL DEFAULT 'undergrad', -- undergrad | vocational | highschool | guest
    country TEXT NOT NULL DEFAULT 'CHN',
    subdivision TEXT NOT NULL DEFAULT '',
    logo_url TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (contest_id, id)
);

CREATE TABLE IF NOT EXISTS groups (
    id TEXT NOT NULL,
    contest_id TEXT NOT NULL,
    icpc_id TEXT NOT NULL DEFAULT '',
    name TEXT NOT NULL,
    is_hidden INTEGER NOT NULL DEFAULT 0,
    is_default INTEGER NOT NULL DEFAULT 0,
    sort_order INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (contest_id, id)
);

CREATE TABLE IF NOT EXISTS problems (
    id TEXT NOT NULL,
    contest_id TEXT NOT NULL,
    label TEXT NOT NULL,
    name TEXT NOT NULL,
    ordinal INTEGER NOT NULL DEFAULT 0,
    rgb TEXT NOT NULL DEFAULT '#3B82F6',
    color_name TEXT NOT NULL DEFAULT '蓝色',
    time_limit_ms INTEGER NOT NULL DEFAULT 1000,
    memory_limit_mb INTEGER NOT NULL DEFAULT 256,
    PRIMARY KEY (contest_id, id)
);

CREATE TABLE IF NOT EXISTS teams (
    id TEXT NOT NULL,
    contest_id TEXT NOT NULL,
    icpc_id TEXT NOT NULL,
    org_id TEXT NOT NULL DEFAULT '',
    name TEXT NOT NULL,
    display_name TEXT NOT NULL DEFAULT '',
    department_name TEXT NOT NULL DEFAULT '',
    class_name TEXT NOT NULL DEFAULT '',
    coach_name TEXT NOT NULL DEFAULT '',
    group_ids TEXT NOT NULL DEFAULT '["participants"]',
    is_star INTEGER NOT NULL DEFAULT 0,
    is_girl_team INTEGER NOT NULL DEFAULT 0,
    is_freshman INTEGER NOT NULL DEFAULT 0,
    hidden INTEGER NOT NULL DEFAULT 0,
    disqualified INTEGER NOT NULL DEFAULT 0,
    oj_username TEXT NOT NULL DEFAULT '',
    oj_password TEXT NOT NULL DEFAULT '',
    team_portal_pass TEXT NOT NULL DEFAULT '',
    checkin_stage TEXT NOT NULL DEFAULT 'PRE_LOCKED',
    checked_in_at TEXT DEFAULT NULL,
    relogin_locked INTEGER NOT NULL DEFAULT 0,
    avatar_url TEXT NOT NULL DEFAULT '',
    photo_url TEXT NOT NULL DEFAULT '',
    extra_json TEXT NOT NULL DEFAULT '{}',
    PRIMARY KEY (contest_id, id)
);

CREATE TABLE IF NOT EXISTS team_photos (
    id TEXT PRIMARY KEY,
    contest_id TEXT NOT NULL,
    team_id TEXT NOT NULL,
    room_id TEXT NOT NULL DEFAULT '',
    seat_code TEXT NOT NULL DEFAULT '',
    photo_url TEXT NOT NULL,
    tag TEXT NOT NULL DEFAULT 'desk', -- desk | freeze_focus | ceremony
    is_primary INTEGER NOT NULL DEFAULT 1,
    photographer TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS persons (
    id TEXT NOT NULL,
    contest_id TEXT NOT NULL,
    team_id TEXT NOT NULL,
    student_no TEXT NOT NULL DEFAULT '',
    name TEXT NOT NULL,
    gender TEXT NOT NULL DEFAULT '',
    role TEXT NOT NULL DEFAULT 'contestant', -- contestant | reserve | coach
    phone TEXT NOT NULL DEFAULT '',
    tshirt_size TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (contest_id, id)
);

CREATE TABLE IF NOT EXISTS buildings (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    address TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS rooms (
    id TEXT PRIMARY KEY,
    building_id TEXT NOT NULL DEFAULT 'default',
    name TEXT NOT NULL,
    floor_z INTEGER NOT NULL DEFAULT 1,
    width_px INTEGER NOT NULL DEFAULT 1200,
    height_px INTEGER NOT NULL DEFAULT 800,
    rows_hint INTEGER NOT NULL DEFAULT 8,
    cols_hint INTEGER NOT NULL DEFAULT 8,
    vector_elements TEXT NOT NULL DEFAULT '[]', -- walls, doors, podium, aisles SVG/JSON shapes
    print_paused INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS seats (
    id TEXT PRIMARY KEY,
    room_id TEXT NOT NULL,
    seat_code TEXT NOT NULL, -- e.g. 302-015
    row_idx INTEGER NOT NULL DEFAULT 0,
    col_idx INTEGER NOT NULL DEFAULT 0,
    pos_x REAL NOT NULL DEFAULT 0,
    pos_y REAL NOT NULL DEFAULT 0,
    rotation REAL NOT NULL DEFAULT 0,
    bound_ip TEXT NOT NULL DEFAULT '',
    bound_mac TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'normal' -- normal | broken | spare | disabled
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_seats_code ON seats(seat_code);

CREATE TABLE IF NOT EXISTS seat_assignments (
    contest_id TEXT NOT NULL,
    seat_id TEXT NOT NULL,
    team_id TEXT NOT NULL,
    device_id TEXT NOT NULL DEFAULT '',
    assigned_at TEXT NOT NULL,
    PRIMARY KEY (contest_id, seat_id),
    UNIQUE (contest_id, team_id)
);

CREATE TABLE IF NOT EXISTS devices (
    client_id TEXT PRIMARY KEY,
    client_type TEXT NOT NULL, -- exam | balloon_printer | code_printer | screen | command | presentation | rider
    name TEXT NOT NULL DEFAULT '',
    machine_fp TEXT NOT NULL DEFAULT '',
    subnet_cidr TEXT NOT NULL DEFAULT '',
    ip_addr TEXT NOT NULL DEFAULT '',
    room_id TEXT NOT NULL DEFAULT '',
    seat_id TEXT NOT NULL DEFAULT '',
    contest_id TEXT NOT NULL DEFAULT '',
    version TEXT NOT NULL DEFAULT '1.0.0',
    hls_stream_url TEXT NOT NULL DEFAULT '',
    recording_started_at TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'online',
    display_config TEXT NOT NULL DEFAULT '{}',
    feature_flags TEXT NOT NULL DEFAULT '{}',
    telemetry_json TEXT NOT NULL DEFAULT '{}',
    last_seen_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS clics_events (
    seq INTEGER PRIMARY KEY AUTOINCREMENT,
    contest_id TEXT NOT NULL,
    token TEXT NOT NULL,
    event_type TEXT NOT NULL,
    entity_id TEXT DEFAULT NULL,
    data_json TEXT NOT NULL,
    is_frozen INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_clics_events_contest_seq ON clics_events(contest_id, seq);

CREATE TABLE IF NOT EXISTS submissions (
    id TEXT NOT NULL,
    contest_id TEXT NOT NULL,
    team_id TEXT NOT NULL,
    problem_id TEXT NOT NULL,
    language_id TEXT NOT NULL,
    submit_time TEXT NOT NULL,
    contest_time TEXT NOT NULL,
    client_ip TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (contest_id, id)
);

CREATE TABLE IF NOT EXISTS judgements (
    id TEXT NOT NULL,
    contest_id TEXT NOT NULL,
    submission_id TEXT NOT NULL,
    judgement_type_id TEXT NOT NULL, -- '' when pending
    start_time TEXT NOT NULL,
    start_contest_time TEXT NOT NULL,
    end_time TEXT NOT NULL DEFAULT '',
    end_contest_time TEXT NOT NULL DEFAULT '',
    is_frozen INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (contest_id, id)
);

CREATE TABLE IF NOT EXISTS balloon_tasks (
    id TEXT PRIMARY KEY,
    contest_id TEXT NOT NULL,
    submission_id TEXT NOT NULL,
    team_id TEXT NOT NULL,
    problem_id TEXT NOT NULL,
    problem_label TEXT NOT NULL,
    rgb TEXT NOT NULL,
    color_name TEXT NOT NULL,
    room_id TEXT NOT NULL DEFAULT '',
    room_name TEXT NOT NULL DEFAULT '',
    seat_code TEXT NOT NULL DEFAULT '',
    is_first_blood INTEGER NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'PENDING', -- PENDING | PRINTED | CLAIMED | DELIVERED
    rider_id TEXT NOT NULL DEFAULT '',
    reprint_count INTEGER NOT NULL DEFAULT 0,
    scan_code TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    printed_at TEXT DEFAULT NULL,
    delivered_at TEXT DEFAULT NULL,
    UNIQUE (contest_id, team_id, problem_id)
);

CREATE TABLE IF NOT EXISTS receipt_templates (
    id TEXT PRIMARY KEY,
    contest_id TEXT NOT NULL,
    name TEXT NOT NULL,
    paper_width_mm INTEGER NOT NULL DEFAULT 58, -- 58 or 80
    template_json TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS print_jobs (
    id TEXT PRIMARY KEY,
    contest_id TEXT NOT NULL,
    team_id TEXT NOT NULL,
    room_id TEXT NOT NULL DEFAULT '',
    room_name TEXT NOT NULL DEFAULT '',
    seat_code TEXT NOT NULL DEFAULT '',
    filename TEXT NOT NULL DEFAULT 'solution.cpp',
    language TEXT NOT NULL DEFAULT 'C++',
    source_code TEXT NOT NULL,
    page_count INTEGER NOT NULL DEFAULT 1,
    status TEXT NOT NULL DEFAULT 'QUEUED', -- QUEUED | PRINTED | DELIVERED | REJECTED
    reprint_count INTEGER NOT NULL DEFAULT 0,
    scan_code TEXT NOT NULL DEFAULT '',
    pdf_path TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    printed_at TEXT DEFAULT NULL,
    delivered_at TEXT DEFAULT NULL
);

CREATE TABLE IF NOT EXISTS policy_profiles (
    id TEXT PRIMARY KEY,
    contest_id TEXT NOT NULL,
    room_id TEXT NOT NULL DEFAULT '', -- '' means global default
    name TEXT NOT NULL,
    allowed_cidrs TEXT NOT NULL DEFAULT '["127.0.0.0/8","10.0.0.0/8","172.16.0.0/12","192.168.0.0/16"]',
    allowed_urls TEXT NOT NULL DEFAULT '["https://acm.creative3605.com/*"]',
    network_enforce_mode TEXT NOT NULL DEFAULT 'MANDATORY', -- MANDATORY | AUDIT_ONLY | DISABLED
    allowed_domains TEXT NOT NULL DEFAULT '["acm.creative3605.com"]',
    policy_version INTEGER NOT NULL DEFAULT 1,
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS policy_rules (
    id TEXT PRIMARY KEY,
    profile_id TEXT NOT NULL,
    category TEXT NOT NULL, -- PROCESS | FILE | WEB
    pattern TEXT NOT NULL,
    match_type TEXT NOT NULL DEFAULT 'exact', -- exact | prefix | wildcard | sha256
    action TEXT NOT NULL DEFAULT 'IGNORE', -- IGNORE | WATCH | BLOCK
    note TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS learning_samples (
    id TEXT PRIMARY KEY,
    contest_id TEXT NOT NULL,
    room_id TEXT NOT NULL DEFAULT '',
    category TEXT NOT NULL, -- PROCESS | FILE | WEB
    fingerprint TEXT NOT NULL,
    display_value TEXT NOT NULL,
    signer_or_parent TEXT NOT NULL DEFAULT '',
    sha256 TEXT NOT NULL DEFAULT '',
    hit_count INTEGER NOT NULL DEFAULT 1,
    device_count INTEGER NOT NULL DEFAULT 1,
    tag_status TEXT NOT NULL DEFAULT 'UNTAGGED', -- UNTAGGED | IGNORE | WATCH | BLOCK
    last_seen_at TEXT NOT NULL,
    UNIQUE (contest_id, category, fingerprint)
);

CREATE TABLE IF NOT EXISTS proctor_alerts (
    id TEXT PRIMARY KEY,
    contest_id TEXT NOT NULL,
    room_id TEXT NOT NULL DEFAULT '',
    seat_code TEXT NOT NULL DEFAULT '',
    team_id TEXT NOT NULL DEFAULT '',
    device_id TEXT NOT NULL DEFAULT '',
    severity TEXT NOT NULL DEFAULT 'HIGH', -- WATCH | HIGH | CRITICAL
    alert_type TEXT NOT NULL, -- REMOTE_LOGIN | ABNORMAL_OFFLINE | BLOCK_PROCESS | WATCH_EVENT | USB_STORAGE | RNDIS_TETHER | MULTI_MONITOR | BULK_PASTE
    title TEXT NOT NULL,
    detail_json TEXT NOT NULL DEFAULT '{}',
    screenshot_url TEXT NOT NULL DEFAULT '',
    video_offset_sec INTEGER NOT NULL DEFAULT 0,
    hit_count INTEGER NOT NULL DEFAULT 1,
    status TEXT NOT NULL DEFAULT 'OPEN', -- OPEN | ACKNOWLEDGED | CONFIRMED_CHEAT | DISMISSED
    handled_by TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS floor_tickets (
    id TEXT PRIMARY KEY,
    contest_id TEXT NOT NULL,
    room_id TEXT NOT NULL DEFAULT '',
    seat_code TEXT NOT NULL DEFAULT '',
    team_id TEXT NOT NULL DEFAULT '',
    device_id TEXT NOT NULL DEFAULT '',
    category TEXT NOT NULL DEFAULT 'TECH_HELP', -- IDENTITY_ISSUE | HARDWARE_FAULT | PAPER_PEN | OTHER
    message TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'OPEN', -- OPEN | CLAIMED | RESOLVED
    assignee TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    resolved_at TEXT DEFAULT NULL
);

CREATE TABLE IF NOT EXISTS broadcasts (
    id TEXT PRIMARY KEY,
    contest_id TEXT NOT NULL,
    room_id TEXT NOT NULL DEFAULT '', -- '' means all rooms
    level TEXT NOT NULL DEFAULT 'INFO', -- INFO | WARN | URGENT
    title TEXT NOT NULL,
    content TEXT NOT NULL,
    channels TEXT NOT NULL DEFAULT '["exam","screen","portal","rider"]',
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS awards (
    id TEXT NOT NULL,
    contest_id TEXT NOT NULL,
    citation TEXT NOT NULL,
    award_tier TEXT NOT NULL DEFAULT 'MEDAL', -- GOLD | SILVER | BRONZE | FIRST_PRIZE | SECOND_PRIZE | THIRD_PRIZE | HONORABLE | FIRST_BLOOD | GROUP_BEST | TENACITY
    display_mode TEXT NOT NULL DEFAULT 'DETAIL',
    sort_order INTEGER NOT NULL DEFAULT 0,
    team_ids_json TEXT NOT NULL DEFAULT '[]',
    PRIMARY KEY (contest_id, id)
);

CREATE TABLE IF NOT EXISTS certificates (
    code TEXT PRIMARY KEY,
    contest_id TEXT NOT NULL,
    award_id TEXT NOT NULL,
    team_id TEXT NOT NULL,
    citation TEXT NOT NULL,
    team_name TEXT NOT NULL,
    org_name TEXT NOT NULL,
    members_text TEXT NOT NULL,
    coach_name TEXT NOT NULL DEFAULT '',
    scan_code TEXT NOT NULL,
    pdf_path TEXT NOT NULL DEFAULT '',
    issued_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS remote_commands (
    id TEXT PRIMARY KEY,
    contest_id TEXT NOT NULL DEFAULT '',
    scope_type TEXT NOT NULL, -- CLIENT | ROOM | TYPE | CONTEST
    scope_target TEXT NOT NULL,
    action TEXT NOT NULL,
    payload_json TEXT NOT NULL DEFAULT '{}',
    issued_by TEXT NOT NULL DEFAULT 'admin',
    ack_count INTEGER NOT NULL DEFAULT 0,
    last_ack_json TEXT NOT NULL DEFAULT '{}',
    expires_at TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS portal_users (
    id TEXT PRIMARY KEY,
    username TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    role TEXT NOT NULL, -- admin | staff | proctor | coach | team | balloon | presentation | presAdmin | public
    contest_id TEXT NOT NULL DEFAULT '',
    org_id TEXT NOT NULL DEFAULT '',
    team_id TEXT NOT NULL DEFAULT '',
    room_scopes TEXT NOT NULL DEFAULT '[]', -- JSON array of room IDs
    api_token TEXT NOT NULL UNIQUE,
    display_name TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS cas_manifests (
    app_id TEXT NOT NULL, -- exam-client | screen-client | balloon-client | print-client | command-client | live-client | launcher
    version TEXT NOT NULL,
    platform TEXT NOT NULL DEFAULT 'windows-x64',
    entry_exe TEXT NOT NULL DEFAULT '',
    total_size INTEGER NOT NULL DEFAULT 0,
    manifest_json TEXT NOT NULL,
    published_at TEXT NOT NULL,
    PRIMARY KEY (app_id, version)
);
