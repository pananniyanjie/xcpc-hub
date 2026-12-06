-- XCPC-Hub v2.1 Product Redesign Schema Upgrade (Docs 02, 05, 06, 08, 12, 13, 14, 15)

CREATE TABLE IF NOT EXISTS roles (
    id TEXT PRIMARY KEY,
    code TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    is_builtin INTEGER NOT NULL DEFAULT 0,
    permissions TEXT NOT NULL DEFAULT '[]',
    priority INTEGER NOT NULL DEFAULT 100,
    default_home TEXT NOT NULL DEFAULT '/console',
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS user_role_bindings (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL,
    role_id TEXT NOT NULL,
    contest_id TEXT NOT NULL DEFAULT '',
    room_ids TEXT NOT NULL DEFAULT '[]',
    org_ids TEXT NOT NULL DEFAULT '[]',
    team_ids TEXT NOT NULL DEFAULT '[]',
    created_by TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS api_tokens (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL,
    name TEXT NOT NULL,
    token_hash TEXT NOT NULL UNIQUE,
    scopes TEXT NOT NULL DEFAULT '[]',
    allowed_cidrs TEXT NOT NULL DEFAULT '[]',
    last_used_at TEXT NOT NULL DEFAULT '',
    expires_at TEXT NOT NULL DEFAULT '',
    revoked_at TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS qr_login_tokens (
    token TEXT PRIMARY KEY,
    user_id TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    used_at TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS institutions (
    id TEXT PRIMARY KEY,
    formal_name TEXT NOT NULL,
    display_name TEXT NOT NULL DEFAULT '',
    short_name TEXT NOT NULL DEFAULT '',
    name_en TEXT NOT NULL DEFAULT '',
    short_name_en TEXT NOT NULL DEFAULT '',
    aliases TEXT NOT NULL DEFAULT '[]',
    logo_light TEXT NOT NULL DEFAULT '',
    logo_dark TEXT NOT NULL DEFAULT '',
    brand_color TEXT NOT NULL DEFAULT '#3370FF',
    country TEXT NOT NULL DEFAULT 'CHN',
    subdivision TEXT NOT NULL DEFAULT '',
    city TEXT NOT NULL DEFAULT '',
    category TEXT NOT NULL DEFAULT 'undergrad',
    icpc_id TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS group_dimensions (
    id TEXT PRIMARY KEY,
    contest_id TEXT NOT NULL,
    name TEXT NOT NULL,
    kind TEXT NOT NULL DEFAULT 'single',
    is_builtin INTEGER NOT NULL DEFAULT 0,
    sort_order INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS team_groups (
    contest_id TEXT NOT NULL,
    team_id TEXT NOT NULL,
    group_id TEXT NOT NULL,
    PRIMARY KEY (contest_id, team_id, group_id)
);

CREATE TABLE IF NOT EXISTS team_scopes (
    id TEXT PRIMARY KEY,
    contest_id TEXT NOT NULL,
    name TEXT NOT NULL,
    expr_json TEXT NOT NULL DEFAULT '{}',
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS first_blood_tracks (
    id TEXT PRIMARY KEY,
    contest_id TEXT NOT NULL,
    name TEXT NOT NULL,
    scope_id TEXT NOT NULL DEFAULT '',
    sort_order INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS award_pools (
    id TEXT PRIMARY KEY,
    contest_id TEXT NOT NULL,
    name TEXT NOT NULL,
    scope_id TEXT NOT NULL DEFAULT '',
    rule_json TEXT NOT NULL DEFAULT '{}',
    adjustments_json TEXT NOT NULL DEFAULT '[]',
    status TEXT NOT NULL DEFAULT 'draft',
    published_at TEXT NOT NULL DEFAULT '',
    sort_order INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS albums (
    id TEXT PRIMARY KEY,
    contest_id TEXT NOT NULL,
    name TEXT NOT NULL,
    cover_photo_id TEXT NOT NULL DEFAULT '',
    is_public INTEGER NOT NULL DEFAULT 1,
    sort_order INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS archives (
    contest_id TEXT PRIMARY KEY,
    slug TEXT NOT NULL UNIQUE,
    status TEXT NOT NULL DEFAULT 'draft',
    sections_json TEXT NOT NULL DEFAULT '{}',
    privacy_json TEXT NOT NULL DEFAULT '{"name_mode":"full","public_photos_only":true}',
    report_markdown TEXT NOT NULL DEFAULT '',
    published_at TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS takedown_requests (
    id TEXT PRIMARY KEY,
    contest_id TEXT NOT NULL,
    photo_id TEXT NOT NULL,
    requester TEXT NOT NULL,
    contact TEXT NOT NULL DEFAULT '',
    reason TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending',
    handled_by TEXT NOT NULL DEFAULT '',
    handled_at TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS paired_screens (
    id TEXT PRIMARY KEY,
    pair_code TEXT NOT NULL,
    screen_type TEXT NOT NULL DEFAULT 'venue',
    name TEXT NOT NULL DEFAULT '',
    contest_id TEXT NOT NULL DEFAULT '',
    client_id TEXT NOT NULL DEFAULT '',
    current_scene TEXT NOT NULL DEFAULT 'idle',
    scene_payload TEXT NOT NULL DEFAULT '{}',
    paired_at TEXT NOT NULL DEFAULT '',
    last_seen_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS tool_accounts (
    id TEXT PRIMARY KEY,
    contest_id TEXT NOT NULL,
    tool_type TEXT NOT NULL,
    name TEXT NOT NULL,
    username TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    api_token TEXT NOT NULL UNIQUE,
    role_scope TEXT NOT NULL DEFAULT 'readonly',
    allowed_cidrs TEXT NOT NULL DEFAULT '[]',
    verified INTEGER NOT NULL DEFAULT 0,
    expires_at TEXT NOT NULL DEFAULT '',
    last_connected_at TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS integration_logs (
    id TEXT PRIMARY KEY,
    contest_id TEXT NOT NULL,
    tool_type TEXT NOT NULL,
    account_name TEXT NOT NULL,
    event_kind TEXT NOT NULL,
    ip_addr TEXT NOT NULL DEFAULT '',
    detail TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS command_receipts (
    command_id TEXT NOT NULL,
    client_id TEXT NOT NULL,
    seat_code TEXT NOT NULL DEFAULT '',
    room_id TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'PENDING',
    message TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL,
    PRIMARY KEY (command_id, client_id)
);

CREATE TABLE IF NOT EXISTS broadcast_receipts (
    broadcast_id TEXT NOT NULL,
    client_id TEXT NOT NULL,
    team_id TEXT NOT NULL DEFAULT '',
    delivered_at TEXT NOT NULL DEFAULT '',
    acked_at TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (broadcast_id, client_id)
);

CREATE TABLE IF NOT EXISTS ticket_messages (
    id TEXT PRIMARY KEY,
    ticket_id TEXT NOT NULL,
    contest_id TEXT NOT NULL,
    sender_role TEXT NOT NULL,
    sender_name TEXT NOT NULL,
    content TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS team_notes (
    id TEXT PRIMARY KEY,
    contest_id TEXT NOT NULL,
    team_id TEXT NOT NULL,
    offset_sec INTEGER NOT NULL DEFAULT 0,
    content TEXT NOT NULL,
    created_by TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS seating_snapshots (
    id TEXT PRIMARY KEY,
    contest_id TEXT NOT NULL,
    snapshot_json TEXT NOT NULL,
    stats_json TEXT NOT NULL DEFAULT '{}',
    is_preview INTEGER NOT NULL DEFAULT 0,
    expires_at TEXT NOT NULL,
    created_by TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS materials_status (
    contest_id TEXT NOT NULL,
    kind TEXT NOT NULL,
    printed_at TEXT NOT NULL,
    printed_by TEXT NOT NULL,
    spec_json TEXT NOT NULL DEFAULT '{}',
    PRIMARY KEY (contest_id, kind)
);

CREATE TABLE IF NOT EXISTS video_recordings (
    id TEXT PRIMARY KEY,
    contest_id TEXT NOT NULL,
    team_id TEXT NOT NULL,
    seat_code TEXT NOT NULL DEFAULT '',
    client_id TEXT NOT NULL DEFAULT '',
    trigger_type TEXT NOT NULL DEFAULT 'event',
    start_time TEXT NOT NULL,
    backfill_from TEXT NOT NULL,
    end_time TEXT NOT NULL DEFAULT '',
    max_end_time TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'RECORDING',
    keep_forever INTEGER NOT NULL DEFAULT 0,
    segments_json TEXT NOT NULL DEFAULT '[]',
    events_json TEXT NOT NULL DEFAULT '[]',
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS schedule_logs (
    id TEXT PRIMARY KEY,
    contest_id TEXT NOT NULL,
    room_id TEXT NOT NULL DEFAULT '',
    actor TEXT NOT NULL,
    from_stage TEXT NOT NULL DEFAULT '',
    to_stage TEXT NOT NULL DEFAULT '',
    action_desc TEXT NOT NULL,
    reason TEXT NOT NULL DEFAULT '',
    delivered_summary TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS audit_logs (
    id TEXT PRIMARY KEY,
    contest_id TEXT NOT NULL DEFAULT '',
    actor_username TEXT NOT NULL,
    actor_name TEXT NOT NULL DEFAULT '',
    actor_roles TEXT NOT NULL DEFAULT '',
    action TEXT NOT NULL,
    target_type TEXT NOT NULL DEFAULT '',
    target_id TEXT NOT NULL DEFAULT '',
    detail TEXT NOT NULL DEFAULT '',
    risk_level TEXT NOT NULL DEFAULT 'low',
    ip_addr TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);
