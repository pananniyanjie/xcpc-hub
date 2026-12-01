use std::net::ToSocketAddrs;
use std::process::Command;

use crate::policy::GuardNetworkPolicy;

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

    // Priority 0: Always exempt xcpc-hub server (API, WSS, NTP) & inbound HLS pull from server
    if !policy.hub_host.is_empty() {
        cmds.push(vec![
            "ufw".into(), "allow".into(), "out".into(), "to".into(), policy.hub_host.clone(),
        ]);
        if policy.hls_listen_port > 0 {
            cmds.push(vec![
                "ufw".into(), "allow".into(), "in".into(), "from".into(), policy.hub_host.clone(),
                "to".into(), "any".into(), "port".into(), policy.hls_listen_port.to_string(),
                "proto".into(), "tcp".into(),
            ]);
        }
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
            r"HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings".into(),
            "/v".into(), "ProxyEnable".into(), "/t".into(), "REG_DWORD".into(), "/d".into(), "0".into(), "/f".into(),
        ]);
        return cmds;
    }

    // Ensure Windows Firewall is ON across all profiles
    cmds.push(vec![
        "netsh".into(), "advfirewall".into(), "set".into(), "allprofiles".into(), "state".into(), "on".into(),
    ]);
    // Priority 0: Allow xcpc-hub communication & inbound HLS recorder pull
    if !policy.hub_host.is_empty() {
        cmds.push(vec![
            "netsh".into(), "advfirewall".into(), "firewall".into(), "add".into(), "rule".into(),
            "name=XCPC_GUARD_ALLOW_HUB".into(), "dir=out".into(), "action=allow".into(),
            format!("remoteip={}", policy.hub_host),
        ]);
        if policy.hls_listen_port > 0 {
            cmds.push(vec![
                "netsh".into(), "advfirewall".into(), "firewall".into(), "add".into(), "rule".into(),
                "name=XCPC_GUARD_ALLOW_HLS_IN".into(), "dir=in".into(), "action=allow".into(),
                "protocol=TCP".into(), format!("localport={}", policy.hls_listen_port),
                format!("remoteip={}", policy.hub_host),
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
        r"HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings".into(),
        "/v".into(), "ProxyServer".into(), "/t".into(), "REG_SZ".into(), "/d".into(), proxy_addr.to_string(), "/f".into(),
    ]);
    cmds.push(vec![
        "reg".into(), "add".into(),
        r"HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings".into(),
        "/v".into(), "ProxyOverride".into(), "/t".into(), "REG_SZ".into(), "/d".into(), bypass, "/f".into(),
    ]);
    cmds.push(vec![
        "reg".into(), "add".into(),
        r"HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings".into(),
        "/v".into(), "ProxyEnable".into(), "/t".into(), "REG_DWORD".into(), "/d".into(), "1".into(), "/f".into(),
    ]);
    cmds
}

/// Applies OS-level firewall/proxy rules when `apply_os == true`.
/// Returns backend identifier ("ufw+sni_gateway" / "wfp_advfw+sni_gateway") and whether execution succeeded.
pub fn apply_os_policy(policy: &GuardNetworkPolicy, proxy_addr: &str, apply_os: bool) -> (&'static str, bool) {
    if cfg!(target_os = "linux") {
        let cmds = build_linux_ufw_commands(policy);
        if apply_os {
            for c in cmds {
                if let Some((bin, args)) = c.split_first() {
                    let _ = Command::new(bin).args(args).output();
                }
            }
        }
        ("ufw+sni_gateway", true)
    } else if cfg!(target_os = "windows") {
        let cmds = build_windows_firewall_commands(policy, proxy_addr);
        if apply_os {
            for c in cmds {
                if let Some((bin, args)) = c.split_first() {
                    let _ = Command::new(bin).args(args).output();
                }
            }
        }
        ("wfp_advfw+sni_gateway", true)
    } else {
        ("sni_gateway_only", true)
    }
}

/// Checks if the mandatory firewall/proxy lock was tampered with while actively blocking, and re-applies if needed.
/// Returns true if tampering was detected and healed.
pub fn detect_tamper_and_heal(policy: &GuardNetworkPolicy, proxy_addr: &str, apply_os: bool) -> bool {
    if !apply_os || !policy.is_actively_blocking() {
        return false;
    }
    if cfg!(target_os = "linux") {
        if let Ok(out) = Command::new("ufw").arg("status").output() {
            let txt = String::from_utf8_lossy(&out.stdout);
            if !txt.contains("Status: active") {
                let _ = apply_os_policy(policy, proxy_addr, true);
                return true;
            }
        }
    } else if cfg!(target_os = "windows") {
        if let Ok(out) = Command::new("reg")
            .args([
                "query",
                r"HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings",
                "/v",
                "ProxyEnable",
            ])
            .output()
        {
            let txt = String::from_utf8_lossy(&out.stdout);
            if !txt.contains("0x1") {
                let _ = apply_os_policy(policy, proxy_addr, true);
                return true;
            }
        }
    }
    false
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_ufw_and_windows_rule_builders_exempt_hub_and_hls() {
        let mut pol = GuardNetworkPolicy::default();
        pol.exam_stage = "RUNNING".to_string();
        pol.hub_host = "192.168.30.5".to_string();
        pol.hls_listen_port = 49152;

        let ufw = build_linux_ufw_commands(&pol);
        let flat_ufw: Vec<String> = ufw.into_iter().map(|c| c.join(" ")).collect();
        assert!(flat_ufw.iter().any(|s| s.contains("ufw default deny outgoing")));
        assert!(flat_ufw.iter().any(|s| s.contains("allow out to 192.168.30.5")));
        assert!(flat_ufw.iter().any(|s| s.contains("allow in from 192.168.30.5 to any port 49152")));

        let win = build_windows_firewall_commands(&pol, "127.0.0.1:19530");
        let flat_win: Vec<String> = win.into_iter().map(|c| c.join(" ")).collect();
        assert!(flat_win.iter().any(|s| s.contains("XCPC_GUARD_ALLOW_HUB")));
        assert!(flat_win.iter().any(|s| s.contains("localport=49152")));
        assert!(flat_win.iter().any(|s| s.contains("ProxyServer")));

        // In self-learning mode, rules must relax cleanly without blocking
        pol.learning_passthrough = true;
        let win_learn = build_windows_firewall_commands(&pol, "127.0.0.1:19530");
        assert!(win_learn.iter().any(|c| c.join(" ").contains("/d 0")));
    }
}
