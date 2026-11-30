use std::env;
use std::io::{BufRead, BufReader, Write};
use std::net::{TcpListener, TcpStream};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

#[derive(Clone, Debug)]
pub struct GuardState {
    pub exam_stage: String,
    pub allowed_cidrs: Vec<String>,
    pub last_client_heartbeat: Instant,
    pub restart_count: u32,
}

fn handle_ipc_client(stream: TcpStream, state: Arc<Mutex<GuardState>>) {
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
        let mut guard = state.lock().unwrap();
        guard.last_client_heartbeat = Instant::now();

        if trimmed.starts_with("STAGE:") {
            guard.exam_stage = trimmed.trim_start_matches("STAGE:").trim().to_string();
            let _ = writeln!(writer, "{{\"ok\":true,\"stage\":\"{}\"}}", guard.exam_stage);
        } else if trimmed.starts_with("ALLOW_CIDRS:") {
            let cidrs: Vec<String> = trimmed
                .trim_start_matches("ALLOW_CIDRS:")
                .split(',')
                .filter(|s| !s.is_empty())
                .map(|s| s.trim().to_string())
                .collect();
            guard.allowed_cidrs = cidrs;
            let _ = writeln!(writer, "{{\"ok\":true,\"cidr_count\":{}}}", guard.allowed_cidrs.len());
        } else {
            let _ = writeln!(
                writer,
                "{{\"ok\":true,\"pong\":true,\"stage\":\"{}\",\"restarts\":{}}}",
                guard.exam_stage, guard.restart_count
            );
        }
    }
}

fn main() {
    let mut ipc_addr = "127.0.0.1:19528".to_string();
    let args: Vec<String> = env::args().collect();
    for i in 0..args.len() {
        if args[i] == "--ipc" && i + 1 < args.len() {
            ipc_addr = args[i + 1].clone();
        }
    }

    let state = Arc::new(Mutex::new(GuardState {
        exam_stage: "PRE_LOCKED".to_string(),
        allowed_cidrs: vec![
            "127.0.0.0/8".to_string(),
            "10.0.0.0/8".to_string(),
            "172.16.0.0/12".to_string(),
            "192.168.0.0/16".to_string(),
        ],
        last_client_heartbeat: Instant::now(),
        restart_count: 0,
    }));

    let listener = TcpListener::bind(&ipc_addr).expect("bind local guard IPC");
    let _ = listener.set_nonblocking(false);
    println!("[xcpc-guard-svc] Companion service listening on {}", ipc_addr);

    for incoming in listener.incoming() {
        if let Ok(stream) = incoming {
            let _ = stream.set_read_timeout(Some(Duration::from_secs(30)));
            let st_clone = Arc::clone(&state);
            std::thread::spawn(move || handle_ipc_client(stream, st_clone));
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_guard_ipc_protocol() {
        let listener = TcpListener::bind("127.0.0.1:0").unwrap();
        let addr = listener.local_addr().unwrap();
        let state = Arc::new(Mutex::new(GuardState {
            exam_stage: "PRE_LOCKED".to_string(),
            allowed_cidrs: vec![],
            last_client_heartbeat: Instant::now(),
            restart_count: 0,
        }));
        let st_srv = Arc::clone(&state);
        std::thread::spawn(move || {
            if let Ok((stream, _)) = listener.accept() {
                handle_ipc_client(stream, st_srv);
            }
        });

        let mut cli = TcpStream::connect(addr).unwrap();
        writeln!(cli, "STAGE:RUNNING").unwrap();
        let mut rdr = BufReader::new(cli);
        let mut resp = String::new();
        rdr.read_line(&mut resp).unwrap();
        assert!(resp.contains("\"stage\":\"RUNNING\""));
    }
}
