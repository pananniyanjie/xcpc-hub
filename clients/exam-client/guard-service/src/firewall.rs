use std::env;
use std::fs;
use std::net::ToSocketAddrs;
use std::path::PathBuf;
use std::process::Command;

use crate::policy::GuardNetworkPolicy;

const WINDOWS_INTERNET_SETTINGS: &str = r"HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings";

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct WindowsGuardSnapshot {
    pub domain_on: bool,
    pub private_on: bool,
    pub public_on: bool,
    pub proxy_enable: String,
    pub proxy_server: String,
    pub proxy_override: String,
}

fn backup_file_path() -> PathBuf {
    if let Ok(custom) = env::var("XCPC_GUARD_BACKUP_PATH") {
        let trimmed = custom.trim();
        if !trimmed.is_empty() {
            return PathBuf::from(trimmed);
        }
    }
    let home = env::var("USERPROFILE")
        .or_else(|_| env::var("HOME"))
        .unwrap_or_else(|_| ".".to_string());
    PathBuf::from(home)
        .join(".xcpc-exam-client")
        .join("guard_state_backup.json")
}

fn escape_json(s: &str) -> String {
    s.replace('\\', "\\\\").replace('"', "\\\"")
}

fn parse_json_bool(raw: &str, key: &str, default_val: bool) -> bool {
    let needle = format!("\"{}\"", key);
    let Some(idx) = raw.find(&needle) else { return default_val };
    let rest = &raw[idx + needle.len()..];
    let Some(colon) = rest.find(':') else { return default_val };
    let after = rest[colon + 1..].trim_start();
    if after.starts_with("true") {
        true
    } else if after.starts_with("false") {
        false
    } else {
        default_val
    }
}

fn parse_json_str(raw: &str, key: &str) -> String {
    let needle = format!("\"{}\"", key);
    let Some(idx) = raw.find(&needle) else { return String::new() };
    let rest = &raw[idx + needle.len()..];
    let Some(colon) = rest.find(':') else { return String::new() };
    let after = rest[colon + 1..].trim_start();
    if !after.starts_with('"') {
        return String::new();
    }
    let mut out = String::new();
    let mut esc = false;
    for ch in after[1..].chars() {
        if esc {
            out.push(ch);
            esc = false;
        } else if ch == '\\' {
            esc = true;
        } else if ch == '"' {
            return out;
        } else {
            out.push(ch);
        }
    }
    String::new()
}

impl WindowsGuardSnapshot {
    pub fn to_json(&self) -> String {
        format!(
            "{{\"domain_on\":{},\"private_on\":{},\"public_on\":{},\"proxy_enable\":\"{}\",\"proxy_server\":\"{}\",\"proxy_override\":\"{}\"}}",
            self.domain_on,
            self.private_on,
            self.public_on,
            escape_json(&self.proxy_enable),
            escape_json(&self.proxy_server),
            escape_json(&self.proxy_override)
        )
    }

    pub fn from_json(raw: &str) -> Option<Self> {
        if !raw.contains("\"domain_on\"") {
            return None;
        }
        Some(Self {
            domain_on: parse_json_bool(raw, "domain_on", true),
            private_on: parse_json_bool(raw, "private_on", true),
            public_on: parse_json_bool(raw, "public_on", true),
            proxy_enable: parse_json_str(raw, "proxy_enable"),
            proxy_server: parse_json_str(raw, "proxy_server"),
            proxy_override: parse_json_str(raw, "proxy_override"),
        })
    }
}

/// Parses `netsh advfirewall show <profile>` stdout (English & Chinese Windows localized output)
/// to determine whether that firewall profile was ON prior to exam enforcement.
pub fn parse_netsh_profile_on(output: &str) -> bool {
    for line in output.lines() {
        let trimmed = line.trim();
        let lower = trimmed.to_ascii_lowercase();
        if lower.starts_with("state") || trimmed.starts_with("状态") {
            if lower.ends_with("off") || trimmed.ends_with("关闭") {
                return false;
            }
            if lower.ends_with("on") || trimmed.ends_with("启用") {
                return true;
            }
        }
    }
    true
}

fn query_windows_profile_on(profile: &str) -> bool {
    command("netsh")
        .args(["advfirewall", "show", profile])
        .output()
        .ok()
        .map(|o| parse_netsh_profile_on(&String::from_utf8_lossy(&o.stdout)))
        .unwrap_or(true)
}

/// Captures pre-exam Windows Firewall & Internet Settings snapshot once (preserving any un-restored crash snapshot).
pub fn snapshot_windows_state_once() {
    if !cfg!(target_os = "windows") {
        return;
    }
    let path = backup_file_path();
    if path.exists() {
        return;
    }
    let snap = WindowsGuardSnapshot {
        domain_on: query_windows_profile_on("domainprofile"),
        private_on: query_windows_profile_on("privateprofile"),
        public_on: query_windows_profile_on("publicprofile"),
        proxy_enable: windows_proxy_value("ProxyEnable").unwrap_or_default(),
        proxy_server: windows_proxy_value("ProxyServer").unwrap_or_default(),
        proxy_override: windows_proxy_value("ProxyOverride").unwrap_or_default(),
    };
    if let Some(parent) = path.parent() {
        let _ = fs::create_dir_all(parent);
    }
    let _ = fs::write(&path, snap.to_json());
}

/// Restores Windows Firewall 3-profile states and HKCU proxy settings to pre-exam snapshot and cleans rules.
pub fn restore_os_state(proxy_addr: &str) -> bool {
    if !cfg!(target_os = "windows") {
        if cfg!(target_os = "linux") {
            let _ = command("ufw").args(["default", "allow", "outgoing"]).output();
        }
        return true;
    }

    for rule in [
        "name=XCPC_GUARD_BLOCK_DIRECT_WEB",
        "name=XCPC_GUARD_ALLOW_HUB",
        "name=XCPC_GUARD_ALLOW_HLS_IN",
    ] {
        let _ = command("netsh")
            .args(["advfirewall", "firewall", "delete", "rule", rule])
            .output();
    }

    let path = backup_file_path();
    if let Ok(raw) = fs::read_to_string(&path) {
        if let Some(snap) = WindowsGuardSnapshot::from_json(&raw) {
            for (prof, was_on) in [
                ("domainprofile", snap.domain_on),
                ("privateprofile", snap.private_on),
                ("publicprofile", snap.public_on),
            ] {
                let _ = command("netsh")
                    .args([
                        "advfirewall",
                        "set",
                        prof,
                        "state",
                        if was_on { "on" } else { "off" },
                    ])
                    .output();
            }
            let was_proxy_on = snap.proxy_enable.trim().eq_ignore_ascii_case("0x1")
                || snap.proxy_enable.trim() == "1";
            if was_proxy_on && !snap.proxy_server.is_empty() && snap.proxy_server != proxy_addr {
                let _ = command("reg")
                    .args([
                        "add",
                        WINDOWS_INTERNET_SETTINGS,
                        "/v",
                        "ProxyServer",
                        "/t",
                        "REG_SZ",
                        "/d",
                        &snap.proxy_server,
                        "/f",
                    ])
                    .output();
                if !snap.proxy_override.is_empty() {
                    let _ = command("reg")
                        .args([
                            "add",
                            WINDOWS_INTERNET_SETTINGS,
                            "/v",
                            "ProxyOverride",
                            "/t",
                            "REG_SZ",
                            "/d",
                            &snap.proxy_override,
                            "/f",
                        ])
                        .output();
                }
                let _ = command("reg")
                    .args([
                        "add",
                        WINDOWS_INTERNET_SETTINGS,
                        "/v",
                        "ProxyEnable",
                        "/t",
                        "REG_DWORD",
                        "/d",
                        "1",
                        "/f",
                    ])
                    .output();
            } else {
                let _ = command("reg")
                    .args([
                        "add",
                        WINDOWS_INTERNET_SETTINGS,
                        "/v",
                        "ProxyEnable",
                        "/t",
                        "REG_DWORD",
                        "/d",
                        "0",
                        "/f",
                    ])
                    .output();
            }
            let _ = fs::remove_file(&path);
            return true;
        }
    }

    if windows_proxy_value("ProxyServer").as_deref() == Some(proxy_addr) {
        let _ = command("reg")
            .args([
                "add",
                WINDOWS_INTERNET_SETTINGS,
                "/v",
                "ProxyEnable",
                "/t",
                "REG_DWORD",
                "/d",
                "0",
                "/f",
            ])
            .output();
    }
    true
}

/// Generates the exact Linux `ufw` command sequence required to enforce default-deny outbound
/// while permanently exempting loopback, xcpc-hub server, inbound HLS recorder pull, and resolved allowlist IPs.
pub fn build_linux_ufw_commands(policy: &GuardNetworkPolicy) -> Vec<Vec<String>> {
    let mut cmds: Vec<Vec<String>> = Vec::new();
    if !policy.is_actively_blocking() {
        // Self-learning / registration / disabled mode: allow outbound cleanly
        cmds.push(vec!["ufw".into(), "default".into(), "allow".into(), "outgoing".into()]);
        return cmds;
    }

    cmds.push(vec!["ufw".into(), "--force".into(), "enable".into()]);
    cmds.push(vec!["ufw".into(), "default".into(), "deny".into(), "outgoing".into()]);
    cmds.push(vec!["ufw".into(), "default".into(), "deny".into(), "incoming".into()]);
    cmds.push(vec!["ufw".into(), "allow".into(), "in".into(), "on".into(), "lo".into()]);
    cmds.push(vec!["ufw".into(), "allow".into(), "out".into(), "on".into(), "lo".into()]);

    // Priority 0: Always exempt xcpc-hub server (API, WSS, NTP, outbound video push).
    // 画面改为考试机出站推送（17 S-01），不再开放任何入站端口。
    if !policy.hub_host.is_empty() {
        cmds.push(vec![
            "ufw".into(), "allow".into(), "out".into(), "to".into(), policy.hub_host.clone(),
        ]);
    }

    // Block UDP 443 (QUIC/HTTP3) to prevent browsers from bypassing SNI inspection
    cmds.push(vec![
        "ufw".into(), "deny".into(), "out".into(), "443/udp".into(),
    ]);

    // Allow configured LAN CIDRs (e.g. P2P peers / local OJ subnets)
    for cidr in &policy.allowed_cidrs {
        cmds.push(vec!["ufw".into(), "allow".into(), "out".into(), "to".into(), cidr.clone()]);
    }

    // Resolve allowlist hostnames to IPs so UFW permits upstream connections made by local SNI gateway
    for host in policy.effective_hostnames() {
        if let Ok(addrs) = (host.as_str(), 443).to_socket_addrs() {
            for sa in addrs {
                cmds.push(vec![
                    "ufw".into(), "allow".into(), "out".into(), "to".into(), sa.ip().to_string(),
                ]);
            }
        }
    }

    cmds
}

/// Generates Windows `netsh advfirewall` & system proxy lock commands (`XCPC_GUARD_*` rule group).
pub fn build_windows_firewall_commands(policy: &GuardNetworkPolicy, proxy_addr: &str) -> Vec<Vec<String>> {
    let mut cmds: Vec<Vec<String>> = Vec::new();
    // Always remove stale XCPC_GUARD rules first for clean idempotent reapply
    cmds.push(vec![
        "netsh".into(), "advfirewall".into(), "firewall".into(), "delete".into(), "rule".into(),
        "name=XCPC_GUARD_BLOCK_DIRECT_WEB".into(),
    ]);
    cmds.push(vec![
        "netsh".into(), "advfirewall".into(), "firewall".into(), "delete".into(), "rule".into(),
        "name=XCPC_GUARD_ALLOW_HUB".into(),
    ]);
    cmds.push(vec![
        "netsh".into(), "advfirewall".into(), "firewall".into(), "delete".into(), "rule".into(),
        "name=XCPC_GUARD_ALLOW_HLS_IN".into(),
    ]);

    if !policy.is_actively_blocking() {
        // Restore system proxy off during self-learning / ended / disabled
        cmds.push(vec![
            "reg".into(), "add".into(),
            WINDOWS_INTERNET_SETTINGS.into(),
            "/v".into(), "ProxyEnable".into(), "/t".into(), "REG_DWORD".into(), "/d".into(), "0".into(), "/f".into(),
        ]);
        return cmds;
    }

    // Ensure Windows Firewall is ON across all profiles
    cmds.push(vec![
        "netsh".into(), "advfirewall".into(), "set".into(), "allprofiles".into(), "state".into(), "on".into(),
    ]);
    // Priority 0: Allow xcpc-hub communication (outbound only; old inbound HLS rule is deleted above)
    if let Ok(addrs) = (policy.hub_host.as_str(), 0).to_socket_addrs() {
        let mut ips: Vec<_> = addrs.map(|addr| addr.ip().to_string()).collect();
        ips.sort_unstable();
        ips.dedup();
        if !ips.is_empty() {
            cmds.push(vec![
                "netsh".into(), "advfirewall".into(), "firewall".into(), "add".into(), "rule".into(),
                "name=XCPC_GUARD_ALLOW_HUB".into(), "dir=out".into(), "action=allow".into(),
                format!("remoteip={}", ips.join(",")),
            ]);
        }
    }
    // Block direct QUIC UDP 443 to force TCP HTTPS through local SNI gateway
    cmds.push(vec![
        "netsh".into(), "advfirewall".into(), "firewall".into(), "add".into(), "rule".into(),
        "name=XCPC_GUARD_BLOCK_DIRECT_WEB".into(), "dir=out".into(), "action=block".into(),
        "protocol=UDP".into(), "remoteport=443".into(),
    ]);
    // Lock Windows system proxy to local xcpc-guard-svc SNI gateway (with hub & loopback bypassed)
    let bypass = if policy.hub_host.is_empty() {
        "<local>;127.0.0.1;localhost".to_string()
    } else {
        format!("<local>;127.0.0.1;localhost;{}", policy.hub_host)
    };
    cmds.push(vec![
        "reg".into(), "add".into(),
        WINDOWS_INTERNET_SETTINGS.into(),
        "/v".into(), "ProxyServer".into(), "/t".into(), "REG_SZ".into(), "/d".into(), proxy_addr.to_string(), "/f".into(),
    ]);
    cmds.push(vec![
        "reg".into(), "add".into(),
        WINDOWS_INTERNET_SETTINGS.into(),
        "/v".into(), "ProxyOverride".into(), "/t".into(), "REG_SZ".into(), "/d".into(), bypass, "/f".into(),
    ]);
    cmds.push(vec![
        "reg".into(), "add".into(),
        WINDOWS_INTERNET_SETTINGS.into(),
        "/v".into(), "ProxyEnable".into(), "/t".into(), "REG_DWORD".into(), "/d".into(), "1".into(), "/f".into(),
    ]);
    cmds
}

fn command(bin: &str) -> Command {
    let command = Command::new(bin);
    #[cfg(windows)]
    let command = {
        use std::os::windows::process::CommandExt;
        const CREATE_NO_WINDOW: u32 = 0x08000000;
        let mut command = command;
        command.creation_flags(CREATE_NO_WINDOW);
        command
    };
    command
}

fn run_policy_commands(commands: Vec<Vec<String>>, mut run: impl FnMut(&str, &[String]) -> bool) -> bool {
    for cmd in commands {
        let Some((bin, args)) = cmd.split_first() else { continue };
        // The cleanup commands also run on a fresh machine where the rules may not exist.
        let deleting_old_rule = bin == "netsh" && args.get(2).is_some_and(|arg| arg == "delete");
        if !run(bin, args) && !deleting_old_rule {
            return false;
        }
    }
    true
}

fn windows_proxy_value(name: &str) -> Option<String> {
    let out = command("reg")
        .args(["query", WINDOWS_INTERNET_SETTINGS, "/v", name])
        .output()
        .ok()?;
    if !out.status.success() {
        return None;
    }
    String::from_utf8_lossy(&out.stdout).lines().find_map(|line| {
        let mut parts = line.split_whitespace();
        if parts.next()? != name {
            return None;
        }
        parts.next()?; // registry value type
        Some(parts.collect::<Vec<_>>().join(" "))
    })
}

/// Applies the configured OS firewall/proxy commands and reports failures to the caller.
pub fn apply_os_policy(policy: &GuardNetworkPolicy, proxy_addr: &str) -> bool {
    if cfg!(target_os = "windows") && policy.is_actively_blocking() {
        snapshot_windows_state_once();
        // Best-effort start Windows Firewall service (MpsSvc) if stopped on lab image
        let _ = command("sc").args(["start", "MpsSvc"]).output();
    }

    let mut commands = if cfg!(target_os = "windows") {
        build_windows_firewall_commands(policy, proxy_addr)
    } else if cfg!(target_os = "linux") {
        build_linux_ufw_commands(policy)
    } else {
        return false;
    };

    if cfg!(target_os = "windows") && !policy.is_actively_blocking()
        && windows_proxy_value("ProxyServer").as_deref() != Some(proxy_addr)
    {
        commands.retain(|cmd| cmd.first().is_some_and(|bin| bin != "reg"));
    }

    run_policy_commands(commands, |bin, args| {
        command(bin).args(args).output().is_ok_and(|out| out.status.success())
    })
}

/// Returns the result of reapplying the OS rules when their settings have changed.
pub fn detect_tamper_and_heal(policy: &GuardNetworkPolicy, proxy_addr: &str) -> Option<bool> {
    if !policy.is_actively_blocking() {
        return None;
    }
    let tampered = if cfg!(target_os = "linux") {
        command("ufw").arg("status").output().is_ok_and(|out| {
            !String::from_utf8_lossy(&out.stdout).contains("Status: active")
        })
    } else if cfg!(target_os = "windows") {
        windows_proxy_value("ProxyEnable").as_deref() != Some("0x1")
            || windows_proxy_value("ProxyServer").as_deref() != Some(proxy_addr)
    } else {
        false
    };
    tampered.then(|| apply_os_policy(policy, proxy_addr))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_windows_firewall_failure_does_not_enable_proxy() {
        let mut policy = GuardNetworkPolicy::default();
        policy.exam_stage = "RUNNING".to_string();
        let commands = build_windows_firewall_commands(&policy, "127.0.0.1:19530");
        let success = run_policy_commands(commands, |bin, args| {
            assert_eq!(bin, "netsh");
            // Windows may report missing old rules before rejecting the required profile command.
            assert!(args.iter().any(|arg| arg == "delete" || arg == "set"));
            false
        });
        assert!(!success);
    }

    #[test]
    fn test_ufw_and_windows_rule_builders_exempt_hub_without_inbound() {
        let mut pol = GuardNetworkPolicy::default();
        pol.exam_stage = "RUNNING".to_string();
        pol.hub_host = "192.168.30.5".to_string();

        let ufw = build_linux_ufw_commands(&pol);
        let flat_ufw: Vec<String> = ufw.into_iter().map(|c| c.join(" ")).collect();
        assert!(flat_ufw.iter().any(|s| s.contains("ufw default deny outgoing")));
        assert!(flat_ufw.iter().any(|s| s.contains("allow out to 192.168.30.5")));
        assert!(!flat_ufw.iter().any(|s| s.contains("allow in from")));

        let win = build_windows_firewall_commands(&pol, "127.0.0.1:19530");
        let flat_win: Vec<String> = win.into_iter().map(|c| c.join(" ")).collect();
        assert!(flat_win.iter().any(|s| s.contains("XCPC_GUARD_ALLOW_HUB")));
        assert!(!flat_win.iter().any(|s| s.contains("add rule") && s.contains("dir=in")));
        assert!(flat_win.iter().any(|s| s.contains("ProxyServer")));

        // In self-learning mode, rules must relax cleanly without blocking
        pol.learning_passthrough = true;
        let win_learn = build_windows_firewall_commands(&pol, "127.0.0.1:19530");
        assert!(win_learn.iter().any(|c| c.join(" ").contains("/d 0")));
    }

    #[test]
    fn test_snapshot_roundtrip_and_netsh_localized_state_parser() {
        assert!(!parse_netsh_profile_on("Domain Profile Settings:\nState                                 OFF\n"));
        assert!(parse_netsh_profile_on("Domain Profile Settings:\nState                                 ON\n"));
        assert!(!parse_netsh_profile_on("域配置文件设置:\n状态                                  关闭\n"));
        assert!(parse_netsh_profile_on("公用配置文件设置:\n状态                                  启用\n"));

        let snap = WindowsGuardSnapshot {
            domain_on: false,
            private_on: true,
            public_on: false,
            proxy_enable: "0x0".to_string(),
            proxy_server: "127.0.0.1:7890".to_string(),
            proxy_override: "<local>;127.0.0.1".to_string(),
        };
        let parsed = WindowsGuardSnapshot::from_json(&snap.to_json()).expect("parse snapshot json");
        assert_eq!(parsed, snap);
    }
}
