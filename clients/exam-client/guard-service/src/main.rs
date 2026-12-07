mod firewall;
mod policy;
mod proxy_gate;

use std::collections::HashSet;
use std::env;
use std::io::{BufRead, BufReader, Write};
use std::net::{TcpListener, TcpStream};
use std::sync::{Arc, Mutex};
use std::thread;
use std::time::{Duration, Instant};

use policy::{EnforceMode, GuardNetworkPolicy};
use proxy_gate::GateSharedState;

struct ServiceRuntime {
    gate: Arc<Mutex<GateSharedState>>,
    proxy_addr: String,
    apply_os: bool,
    backend_name: &'static str,
    os_policy_result: Option<bool>,
    last_client_heartbeat: Instant,
    tamper_heal_count: u32,
}

fn parse_json_string_array(raw: &str, key: &str) -> Option<Vec<String>> {
    let needle = format!("\"{}\"", key);
    let idx = raw.find(&needle)?;
    let rest = &raw[idx + needle.len()..];
    let start = rest.find('[')?;
    let end = rest[start..].find(']')?;
    let inner = &rest[start + 1..start + end];
    let mut out = Vec::new();
    let mut cur = String::new();
    let mut in_str = false;
    let mut esc = false;
    for ch in inner.chars() {
        if in_str {
            if esc {
                cur.push(ch);
                esc = false;
            } else if ch == '\\' {
                esc = true;
            } else if ch == '"' {
                out.push(cur.clone());
                cur.clear();
                in_str = false;
            } else {
                cur.push(ch);
            }
        } else if ch == '"' {
            in_str = true;
        }
    }
    Some(out)
}

fn parse_json_string(raw: &str, key: &str) -> Option<String> {
    let needle = format!("\"{}\"", key);
    let idx = raw.find(&needle)?;
    let rest = &raw[idx + needle.len()..];
    let colon = rest.find(':')?;
    let after = rest[colon + 1..].trim_start();
    if !after.starts_with('"') {
        return None;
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
            return Some(out);
        } else {
            out.push(ch);
        }
    }
    None
}

fn parse_json_u32(raw: &str, key: &str) -> Option<u32> {
    let needle = format!("\"{}\"", key);
    let idx = raw.find(&needle)?;
    let rest = &raw[idx + needle.len()..];
    let colon = rest.find(':')?;
    let digits: String = rest[colon + 1..]
        .trim_start()
        .chars()
        .take_while(|c| c.is_ascii_digit())
        .collect();
    digits.parse().ok()
}

fn handle_ipc_client(stream: TcpStream, rt: Arc<Mutex<ServiceRuntime>>) {
    let peer_write = match stream.try_clone() {
        Ok(s) => s,
        Err(_) => return,
    };
    let mut writer = peer_write;
    let reader = BufReader::new(stream);

    for line_res in reader.lines() {
        let line = match line_res {
            Ok(l) => l,
            Err(_) => break,
        };
        let trimmed = line.trim();
        if trimmed.is_empty() {
            continue;
        }

        let resp = {
            let mut srv = rt.lock().unwrap();
            srv.last_client_heartbeat = Instant::now();
            let gate_arc = Arc::clone(&srv.gate);
            let mut gate = gate_arc.lock().unwrap();
            let mut need_reapply = false;

            if let Some(stage) = trimmed.strip_prefix("STAGE:") {
                gate.policy.exam_stage = stage.trim().to_string();
                need_reapply = true;
            } else if let Some(hub) = trimmed.strip_prefix("HUB:") {
                gate.policy.hub_host = policy::strip_port(hub.trim()).to_string();
                need_reapply = true;
            } else if let Some(learn) = trimmed.strip_prefix("LEARNING:") {
                gate.policy.learning_passthrough = learn.trim().eq_ignore_ascii_case("ON");
                need_reapply = true;
            } else if let Some(cidrs) = trimmed.strip_prefix("ALLOW_CIDRS:") {
                gate.policy.allowed_cidrs = cidrs
                    .split(',')
                    .map(|s| s.trim().to_string())
                    .filter(|s| !s.is_empty())
                    .collect();
                need_reapply = true;
            } else if let Some(pjson) = trimmed.strip_prefix("POLICY_JSON:") {
                if let Some(m) = parse_json_string(pjson, "enforce_mode") {
                    gate.policy.enforce_mode = EnforceMode::from_str(&m);
                }
                if let Some(doms) = parse_json_string_array(pjson, "allowed_domains") {
                    gate.policy.allowed_domains = doms;
                }
                if let Some(urls) = parse_json_string_array(pjson, "allowed_urls") {
                    gate.policy.allowed_urls = urls;
                }
                if let Some(cidrs) = parse_json_string_array(pjson, "allowed_cidrs") {
                    gate.policy.allowed_cidrs = cidrs;
                }
                if let Some(ver) = parse_json_u32(pjson, "policy_version") {
                    gate.policy.policy_version = ver;
                }
                need_reapply = true;
            } else if trimmed == "RESTORE" {
                gate.policy.enforce_mode = EnforceMode::Disabled;
                if srv.apply_os {
                    let _ = firewall::restore_os_state(&srv.proxy_addr);
                }
                srv.os_policy_result = None;
                need_reapply = false;
            }

            if trimmed == "DRAIN_EVENTS" {
                let evs = std::mem::take(&mut gate.audit_events);
                format!("{{\"ok\":true,\"events\":[{}]}}", evs.join(","))
            } else if trimmed == "DRAIN_LEARNED_DOMAINS" {
                let doms: Vec<String> = gate
                    .learned_domains
                    .drain()
                    .map(|d| format!("\"{}\"", d.replace('"', "")))
                    .collect();
                format!("{{\"ok\":true,\"domains\":[{}]}}", doms.join(","))
            } else {
                let active = gate.policy.is_actively_blocking();
                if srv.apply_os && need_reapply && (active || srv.os_policy_result.is_some()) {
                    let applied = firewall::apply_os_policy(&gate.policy, &srv.proxy_addr);
                    srv.os_policy_result = if active || !applied { Some(applied) } else { None };
                }
                format!(
                    "{{\"ok\":true,\"stage\":\"{}\",\"enforced\":{},\"apply_failed\":{},\"learning\":{},\"policy_version\":{},\"backend\":\"{}\",\"proxy\":\"{}\",\"blocked\":{},\"allowed\":{},\"tamper_heals\":{}}}",
                    gate.policy.exam_stage,
                    active && srv.os_policy_result == Some(true),
                    srv.os_policy_result == Some(false),
                    gate.policy.learning_passthrough,
                    gate.policy.policy_version,
                    srv.backend_name,
                    srv.proxy_addr,
                    gate.blocked_count,
                    gate.allowed_count,
                    srv.tamper_heal_count
                )
            }
        };

        let _ = writeln!(writer, "{}", resp);
    }
}

fn main() {
    let mut ipc_addr = "127.0.0.1:19528".to_string();
    let mut proxy_bind = "127.0.0.1:19530".to_string();
    let mut apply_os = env::var("XCPC_GUARD_APPLY_OS").map(|v| v == "1").unwrap_or(false);
    let mut restore_only = false;

    let args: Vec<String> = env::args().collect();
    for i in 0..args.len() {
        if args[i] == "--ipc" && i + 1 < args.len() {
            ipc_addr = args[i + 1].clone();
        } else if args[i] == "--proxy" && i + 1 < args.len() {
            proxy_bind = args[i + 1].clone();
        } else if args[i] == "--apply-os" {
            apply_os = true;
        } else if args[i] == "--restore-only" {
            restore_only = true;
        }
    }

    if restore_only {
        let _ = firewall::restore_os_state(&proxy_bind);
        return;
    }

    let gate = Arc::new(Mutex::new(GateSharedState {
        policy: GuardNetworkPolicy::default(),
        blocked_count: 0,
        allowed_count: 0,
        audit_events: Vec::new(),
        learned_domains: HashSet::new(),
    }));

    let bound_proxy = proxy_gate::start_proxy_gateway(&proxy_bind, Arc::clone(&gate))
        .expect("bind local SNI allowlist proxy gateway");

    let rt = Arc::new(Mutex::new(ServiceRuntime {
        gate: Arc::clone(&gate),
        proxy_addr: bound_proxy.clone(),
        apply_os,
        backend_name: match (apply_os, env::consts::OS) {
            (true, "linux") => "ufw+sni_gateway",
            (true, "windows") => "wfp_advfw+sni_gateway",
            _ => "sni_gateway_only",
        },
        os_policy_result: None,
        last_client_heartbeat: Instant::now(),
        tamper_heal_count: 0,
    }));

    // 2-second tamper-proof watchdog thread
    let rt_watch = Arc::clone(&rt);
    thread::spawn(move || loop {
        thread::sleep(Duration::from_secs(2));
        let mut srv = rt_watch.lock().unwrap();
        if srv.os_policy_result != Some(true) {
            continue;
        }
        let pol_clone = srv.gate.lock().unwrap().policy.clone();
        let Some(healed) = firewall::detect_tamper_and_heal(&pol_clone, &srv.proxy_addr) else { continue };
        srv.os_policy_result = Some(healed);
        if healed {
            srv.tamper_heal_count += 1;
            let mut g = srv.gate.lock().unwrap();
            g.audit_events.push(
                "{\"alert_type\":\"FIREWALL_TAMPER\",\"severity\":\"CRITICAL\",\"title\":\"检测到防火墙/代理被人为关闭，守护服务已强制恢复锁定\"}"
                    .to_string(),
            );
        }
    });

    let listener = TcpListener::bind(&ipc_addr).expect("bind local guard IPC");
    println!(
        "[xcpc-guard-svc] IPC={} ProxyGateway={} ApplyOS={}",
        ipc_addr, bound_proxy, apply_os
    );

    for incoming in listener.incoming() {
        if let Ok(stream) = incoming {
            let _ = stream.set_read_timeout(Some(Duration::from_secs(30)));
            let rt_clone = Arc::clone(&rt);
            thread::spawn(move || handle_ipc_client(stream, rt_clone));
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_guard_ipc_policy_and_learning_passthrough() {
        let gate = Arc::new(Mutex::new(GateSharedState {
            policy: GuardNetworkPolicy::default(),
            blocked_count: 0,
            allowed_count: 0,
            audit_events: vec![],
            learned_domains: HashSet::new(),
        }));
        let rt = Arc::new(Mutex::new(ServiceRuntime {
            gate: Arc::clone(&gate),
            proxy_addr: "127.0.0.1:19530".to_string(),
            apply_os: false,
            backend_name: "sni_gateway_only",
            os_policy_result: None,
            last_client_heartbeat: Instant::now(),
            tamper_heal_count: 0,
        }));

        let listener = TcpListener::bind("127.0.0.1:0").unwrap();
        let addr = listener.local_addr().unwrap();
        let rt_srv = Arc::clone(&rt);
        thread::spawn(move || {
            if let Ok((stream, _)) = listener.accept() {
                handle_ipc_client(stream, rt_srv);
            }
        });

        let mut cli = TcpStream::connect(addr).unwrap();
        let mut rdr = BufReader::new(cli.try_clone().unwrap());

        writeln!(cli, "STAGE:RUNNING").unwrap();
        let mut line = String::new();
        rdr.read_line(&mut line).unwrap();
        assert!(line.contains("\"enforced\":false"));
        assert!(line.contains("\"apply_failed\":false"));
        assert!(line.contains("\"backend\":\"sni_gateway_only\""));

        line.clear();
        writeln!(
            cli,
            "POLICY_JSON:{{\"enforce_mode\":\"MANDATORY\",\"allowed_domains\":[\"oj.edu.cn\"],\"policy_version\":5}}"
        )
        .unwrap();
        rdr.read_line(&mut line).unwrap();
        assert!(line.contains("\"policy_version\":5"));

        // Self-learning ON must immediately relax enforcement to passthrough
        line.clear();
        writeln!(cli, "LEARNING:ON").unwrap();
        rdr.read_line(&mut line).unwrap();
        assert!(line.contains("\"enforced\":false") && line.contains("\"learning\":true"));
    }
}
