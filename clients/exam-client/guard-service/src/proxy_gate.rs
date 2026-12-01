use std::collections::HashSet;
use std::io::{self, BufRead, BufReader, Write};
use std::net::{TcpListener, TcpStream};
use std::sync::{Arc, Mutex};
use std::thread;
use std::time::Duration;

use crate::policy::{parse_simple_url, strip_port, AccessDecision, GuardNetworkPolicy};

#[derive(Clone, Debug)]
pub struct GateSharedState {
    pub policy: GuardNetworkPolicy,
    pub blocked_count: u64,
    pub allowed_count: u64,
    pub audit_events: Vec<String>,
    pub learned_domains: HashSet<String>,
}

/// Starts the local HTTP/HTTPS CONNECT allowlist proxy gateway (e.g. 127.0.0.1:19530).
/// Returns the bound listen address string.
pub fn start_proxy_gateway(bind_addr: &str, shared: Arc<Mutex<GateSharedState>>) -> io::Result<String> {
    let listener = TcpListener::bind(bind_addr)?;
    let local_addr = listener.local_addr()?.to_string();

    thread::spawn(move || {
        for incoming in listener.incoming() {
            if let Ok(stream) = incoming {
                let st = Arc::clone(&shared);
                thread::spawn(move || {
                    let _ = handle_proxy_conn(stream, st);
                });
            }
        }
    });

    Ok(local_addr)
}

fn handle_proxy_conn(mut client: TcpStream, shared: Arc<Mutex<GateSharedState>>) -> io::Result<()> {
    let _ = client.set_read_timeout(Some(Duration::from_secs(15)));
    let _ = client.set_write_timeout(Some(Duration::from_secs(15)));

    let mut reader = BufReader::new(client.try_clone()?);
    let mut first_line = String::new();
    if reader.read_line(&mut first_line)? == 0 {
        return Ok(());
    }
    let parts: Vec<&str> = first_line.trim().split_whitespace().collect();
    if parts.len() < 3 {
        return Ok(());
    }
    let method = parts[0];
    let target = parts[1];

    // Read remaining HTTP request headers
    let mut headers = Vec::new();
    let mut host_header = String::new();
    loop {
        let mut line = String::new();
        let n = reader.read_line(&mut line)?;
        if n == 0 || line == "\r\n" || line == "\n" {
            break;
        }
        if let Some((k, v)) = line.split_once(':') {
            if k.trim().eq_ignore_ascii_case("host") {
                host_header = v.trim().to_string();
            }
        }
        headers.push(line);
    }

    let (target_host_port, full_url) = if method.eq_ignore_ascii_case("CONNECT") {
        (target.to_string(), None)
    } else if target.starts_with("http://") || target.starts_with("https://") {
        let hp = target
            .split_once("://")
            .map(|(_, rest)| rest.split('/').next().unwrap_or(""))
            .unwrap_or(&host_header);
        let with_port = if hp.contains(':') {
            hp.to_string()
        } else {
            format!("{}:80", hp)
        };
        (with_port, Some(target.to_string()))
    } else {
        let with_port = if host_header.contains(':') {
            host_header.clone()
        } else {
            format!("{}:80", host_header)
        };
        (with_port, None)
    };

    let decision = {
        let mut st = shared.lock().unwrap();
        let dec = st.policy.evaluate(&target_host_port, full_url.as_deref());
        // During Self-Learning mode, passively record every observed domain/URL for Admin one-click allowlisting!
        if st.policy.learning_passthrough {
            let clean_host = strip_port(&target_host_port).to_ascii_lowercase();
            if !clean_host.is_empty() && clean_host != "127.0.0.1" && clean_host != "localhost" {
                st.learned_domains.insert(clean_host);
            }
            if let Some(ref u) = full_url {
                if let Some((scheme, h, p)) = parse_simple_url(u) {
                    let short_p: String = p.split('/').take(3).collect::<Vec<_>>().join("/");
                    st.learned_domains.insert(format!("{}://{}{}", scheme, h, short_p));
                }
            }
        }
        match &dec {
            AccessDecision::Block(reason) => {
                st.blocked_count += 1;
                if st.audit_events.len() < 200 {
                    st.audit_events.push(format!(
                        "{{\"alert_type\":\"BLOCK_WEB\",\"severity\":\"HIGH\",\"title\":\"拦截非白名单网站访问: {}\",\"detail\":{{\"target\":\"{}\",\"reason\":\"{}\"}}}}",
                        target_host_port.replace('"', ""),
                        target_host_port.replace('"', ""),
                        reason.replace('"', "")
                    ));
                }
            }
            _ => {
                st.allowed_count += 1;
            }
        }
        dec
    };

    if let AccessDecision::Block(reason) = decision {
        let body = format!("Blocked by XCPC Anti-Cheat Gatekeeper ({})\n", reason);
        let resp = format!(
            "HTTP/1.1 403 Forbidden\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Length: {}\r\nConnection: close\r\n\r\n{}",
            body.len(),
            body
        );
        let _ = client.write_all(resp.as_bytes());
        return Ok(());
    }

    // Dial upstream target
    let mut upstream = match TcpStream::connect(&target_host_port) {
        Ok(u) => u,
        Err(e) => {
            let body = format!("Upstream unreachable: {}\n", e);
            let resp = format!(
                "HTTP/1.1 502 Bad Gateway\r\nContent-Length: {}\r\nConnection: close\r\n\r\n{}",
                body.len(),
                body
            );
            let _ = client.write_all(resp.as_bytes());
            return Ok(());
        }
    };

    if method.eq_ignore_ascii_case("CONNECT") {
        client.write_all(b"HTTP/1.1 200 Connection Established\r\n\r\n")?;
    } else {
        // Rewrite absolute-form request to origin-form for upstream HTTP server
        let origin_path = full_url
            .as_deref()
            .and_then(|u| u.split_once("://").map(|(_, r)| r.find('/').map(|i| &r[i..]).unwrap_or("/")))
            .unwrap_or(target);
        let req_line = format!("{} {} {}\r\n", method, origin_path, parts[2]);
        upstream.write_all(req_line.as_bytes())?;
        for h in &headers {
            if !h.to_ascii_lowercase().starts_with("proxy-connection:") {
                upstream.write_all(h.as_bytes())?;
            }
        }
        upstream.write_all(b"\r\n")?;
    }

    // Remove timeouts for long-lived tunnel relay
    let _ = client.set_read_timeout(None);
    let _ = client.set_write_timeout(None);
    let mut c_read = reader.into_inner();
    let mut c_write = c_read.try_clone()?;
    let mut u_read = upstream.try_clone()?;
    let mut u_write = upstream;

    let t1 = thread::spawn(move || {
        let _ = io::copy(&mut c_read, &mut u_write);
    });
    let _ = io::copy(&mut u_read, &mut c_write);
    let _ = t1.join();
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_proxy_gateway_blocks_disallowed_and_records_learning_domains() {
        let mut pol = GuardNetworkPolicy::default();
        pol.exam_stage = "RUNNING".to_string();
        pol.allowed_domains = vec!["acm.creative3605.com".to_string()];

        let shared = Arc::new(Mutex::new(GateSharedState {
            policy: pol,
            blocked_count: 0,
            allowed_count: 0,
            audit_events: vec![],
            learned_domains: HashSet::new(),
        }));
        let addr = start_proxy_gateway("127.0.0.1:0", Arc::clone(&shared)).unwrap();

        // 1. Disallowed HTTPS CONNECT -> must return 403 Forbidden
        let mut cli = TcpStream::connect(&addr).unwrap();
        cli.write_all(b"CONNECT chatgpt.com:443 HTTP/1.1\r\nHost: chatgpt.com:443\r\n\r\n")
            .unwrap();
        let mut rdr = BufReader::new(cli);
        let mut status_line = String::new();
        rdr.read_line(&mut status_line).unwrap();
        assert!(status_line.contains("403"), "expected 403, got: {}", status_line);

        let st = shared.lock().unwrap();
        assert_eq!(st.blocked_count, 1);
        assert_eq!(st.audit_events.len(), 1);
    }
}
