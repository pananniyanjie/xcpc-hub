use std::env;
use std::net::{ToSocketAddrs, UdpSocket};
use std::process::Command;
use std::time::{Duration, SystemTime, UNIX_EPOCH};

const NTP_EPOCH_OFFSET: u64 = 2_208_988_800;

#[derive(Debug)]
pub struct PreflightReport {
    pub hostname: String,
    pub os_arch: String,
    pub cpu_threads: usize,
    pub display_count: usize,
    pub ffmpeg_ready: bool,
    pub ntp_reachable: bool,
    pub ntp_offset_ms: i64,
    pub vm_detected: bool,
    pub proxy_configured: bool,
    pub firewall_ready: bool,
    pub network_adapters: Vec<String>,
}

pub fn query_ntp_offset_ms(addr: &str) -> Option<i64> {
    let sock = UdpSocket::bind("0.0.0.0:0").ok()?;
    sock.set_read_timeout(Some(Duration::from_millis(1200))).ok()?;
    sock.set_write_timeout(Some(Duration::from_millis(1200))).ok()?;

    let target = addr.to_socket_addrs().ok()?.next()?;
    let mut pkt = [0u8; 48];
    pkt[0] = 0x23; // VN=4, Mode=3 (Client)

    let t1_ms = now_unix_ms();
    sock.send_to(&pkt, target).ok()?;
    let (n, _) = sock.recv_from(&mut pkt).ok()?;
    if n < 48 {
        return None;
    }
    let t4_ms = now_unix_ms();
    let tx_sec = u32::from_be_bytes([pkt[40], pkt[41], pkt[42], pkt[43]]) as u64;
    let tx_frac = u32::from_be_bytes([pkt[44], pkt[45], pkt[46], pkt[47]]) as u64;
    if tx_sec < NTP_EPOCH_OFFSET {
        return None;
    }
    let server_ms = ((tx_sec - NTP_EPOCH_OFFSET) * 1000) + ((tx_frac * 1000) >> 32);
    let rtt_half = (t4_ms - t1_ms) / 2;
    Some(server_ms as i64 - (t1_ms + rtt_half) as i64)
}

fn now_unix_ms() -> u64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .unwrap_or_default()
        .as_millis() as u64
}

fn detect_displays() -> usize {
    if cfg!(target_os = "windows") {
        if let Ok(out) = Command::new("powershell")
            .args(["-NoProfile", "-Command", "@(Get-CimInstance -Namespace root\\wmi -ClassName WmiMonitorBasicDisplayParams -ErrorAction SilentlyContinue).Count"])
            .output()
        {
            if let Ok(s) = String::from_utf8(out.stdout) {
                if let Ok(cnt) = s.trim().parse::<usize>() {
                    if cnt > 0 {
                        return cnt;
                    }
                }
            }
        }
    }
    1
}

fn detect_adapters() -> Vec<String> {
    if cfg!(target_os = "windows") {
        if let Ok(out) = Command::new("ipconfig").output() {
            let txt = String::from_utf8_lossy(&out.stdout);
            return txt
                .lines()
                .filter(|l| l.contains("IPv4") || l.contains("适配器") || l.contains("adapter"))
                .map(|s| s.trim().replace('"', "'"))
                .take(12)
                .collect();
        }
    }
    vec!["loopback".to_string()]
}

fn detect_vm() -> bool {
    if cfg!(target_os = "windows") {
        if let Ok(out) = Command::new("powershell")
            .args([
                "-NoProfile",
                "-Command",
                "(Get-CimInstance Win32_ComputerSystem -ErrorAction SilentlyContinue).Model",
            ])
            .output()
        {
            let txt = String::from_utf8_lossy(&out.stdout).to_ascii_lowercase();
            for m in ["vmware", "virtualbox", "kvm", "qemu", "virtual machine"] {
                if txt.contains(m) {
                    return true;
                }
            }
        }
    }
    false
}

fn detect_proxy() -> bool {
    if env::var("HTTP_PROXY").is_ok() || env::var("HTTPS_PROXY").is_ok() {
        return true;
    }
    if cfg!(target_os = "windows") {
        if let Ok(out) = Command::new("reg")
            .args([
                "query",
                r"HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings",
                "/v",
                "ProxyEnable",
            ])
            .output()
        {
            return String::from_utf8_lossy(&out.stdout).contains("0x1");
        }
    }
    false
}

fn detect_firewall_ready() -> bool {
    if cfg!(target_os = "linux") {
        return Command::new("ufw").arg("status").output().is_ok();
    }
    if cfg!(target_os = "windows") {
        return Command::new("netsh").args(["advfirewall", "show", "allprofiles", "state"]).output().is_ok();
    }
    false
}

pub fn run_preflight(ntp_addr: &str) -> PreflightReport {
    let hostname = env::var("COMPUTERNAME")
        .or_else(|_| env::var("HOSTNAME"))
        .unwrap_or_else(|_| "contest-pc".to_string());
    let cpu_threads = std::thread::available_parallelism().map(|n| n.get()).unwrap_or(1);
    let ffmpeg_ready = Command::new("ffmpeg").arg("-version").output().is_ok();
    let ntp_res = query_ntp_offset_ms(ntp_addr);

    PreflightReport {
        hostname,
        os_arch: format!("{}-{}", env::consts::OS, env::consts::ARCH),
        cpu_threads,
        display_count: detect_displays(),
        ffmpeg_ready,
        ntp_reachable: ntp_res.is_some(),
        ntp_offset_ms: ntp_res.unwrap_or(0),
        vm_detected: detect_vm(),
        proxy_configured: detect_proxy(),
        firewall_ready: detect_firewall_ready(),
        network_adapters: detect_adapters(),
    }
}

fn main() {
    let mut ntp_addr = "127.0.0.1:1123".to_string();
    let args: Vec<String> = env::args().collect();
    for i in 0..args.len() {
        if args[i] == "--ntp" && i + 1 < args.len() {
            ntp_addr = args[i + 1].clone();
        }
    }
    let rep = run_preflight(&ntp_addr);
    let adapters_json: Vec<String> = rep
        .network_adapters
        .iter()
        .map(|a| format!("\"{}\"", a))
        .collect();
    println!(
        "{{\"hostname\":\"{}\",\"os_arch\":\"{}\",\"cpu_threads\":{},\"display_count\":{},\"ffmpeg_ready\":{},\"ntp_reachable\":{},\"ntp_offset_ms\":{},\"vm_detected\":{},\"proxy_configured\":{},\"firewall_ready\":{},\"multi_monitor_warning\":{},\"network_adapters\":[{}]}}",
        rep.hostname,
        rep.os_arch,
        rep.cpu_threads,
        rep.display_count,
        rep.ffmpeg_ready,
        rep.ntp_reachable,
        rep.ntp_offset_ms,
        rep.vm_detected,
        rep.proxy_configured,
        rep.firewall_ready,
        rep.display_count > 1,
        adapters_json.join(",")
    );
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_preflight_runs_cleanly() {
        let rep = run_preflight("127.0.0.1:9");
        assert!(rep.cpu_threads >= 1);
        assert!(rep.display_count >= 1);
    }
}
