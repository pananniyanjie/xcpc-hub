use std::ffi::CString;
use std::os::raw::c_char;
use std::sync::atomic::{AtomicBool, Ordering};

static KIOSK_HOOK_ENABLED: AtomicBool = AtomicBool::new(false);

#[cfg(target_os = "windows")]
extern "system" {
    fn GetDriveTypeA(lp_root_path_name: *const u8) -> u32;
    fn IsDebuggerPresent() -> i32;
}

const DRIVE_REMOVABLE: u32 = 2;

/// Scans C:\..Z:\ using standard Windows user-mode Win32 API (no kernel driver required)
/// and returns the list of currently mounted removable USB drive roots.
pub fn list_removable_drives() -> Vec<String> {
    let mut drives = Vec::new();
    #[cfg(target_os = "windows")]
    {
        for letter in b'C'..=b'Z' {
            let root = [letter, b':', b'\\', 0u8];
            let dtype = unsafe { GetDriveTypeA(root.as_ptr()) };
            if dtype == DRIVE_REMOVABLE {
                drives.push(format!("{}:\\", letter as char));
            }
        }
    }
    drives
}

/// Checks standard user-mode debugger presence (Win32 IsDebuggerPresent).
pub fn is_debugger_attached() -> bool {
    #[cfg(target_os = "windows")]
    {
        return unsafe { IsDebuggerPresent() != 0 };
    }
    #[cfg(not(target_os = "windows"))]
    {
        false
    }
}

/// Detects common hypervisor / VM indicators from host environment metadata (pure user-mode).
pub fn detect_vm_indicators() -> Vec<String> {
    let mut hits = Vec::new();
    let computer = std::env::var("COMPUTERNAME")
        .or_else(|_| std::env::var("HOSTNAME"))
        .unwrap_or_default()
        .to_ascii_lowercase();
    for marker in ["vmware", "virtualbox", "vbox", "qemu", "kvm", "hyper-v"] {
        if computer.contains(marker) {
            hits.push(format!("hostname:{}", marker));
        }
    }
    hits
}

/// Builds a deterministic JSON summary of local host capabilities, removable USB drives, anti-debug & VM status.
pub fn build_hardware_summary_json() -> String {
    let hostname = std::env::var("COMPUTERNAME")
        .or_else(|_| std::env::var("HOSTNAME"))
        .unwrap_or_else(|_| "unknown-host".to_string());
    let cpus = std::thread::available_parallelism()
        .map(|n| n.get())
        .unwrap_or(1);
    let removable = list_removable_drives();
    let drives_json = removable
        .iter()
        .map(|d| format!("\"{}\"", d.replace('\\', "\\\\")))
        .collect::<Vec<_>>()
        .join(",");
    let vm_hits = detect_vm_indicators();
    let vm_json = vm_hits
        .iter()
        .map(|v| format!("\"{}\"", v.replace('"', "")))
        .collect::<Vec<_>>()
        .join(",");

    format!(
        "{{\"version\":\"2.1.0\",\"hostname\":\"{}\",\"os\":\"{}\",\"arch\":\"{}\",\"cpu_threads\":{},\"removable_drives\":[{}],\"debugger_present\":{},\"vm_indicators\":[{}],\"kiosk_hook_active\":{},\"driver_mode\":\"user_mode_only\"}}",
        hostname.replace('"', ""),
        std::env::consts::OS,
        std::env::consts::ARCH,
        cpus,
        drives_json,
        is_debugger_attached(),
        vm_json,
        KIOSK_HOOK_ENABLED.load(Ordering::Relaxed)
    )
}

#[no_mangle]
pub extern "C" fn xcpc_native_version() -> *mut c_char {
    CString::new("2.1.0").unwrap().into_raw()
}

#[no_mangle]
pub extern "C" fn xcpc_native_usb_storage_count() -> u32 {
    list_removable_drives().len() as u32
}

#[no_mangle]
pub extern "C" fn xcpc_native_is_debugger_present() -> u32 {
    if is_debugger_attached() { 1 } else { 0 }
}

/// Toggles kiosk hotkey-guard flag (used by Electron during lock/registration stages).
#[no_mangle]
pub extern "C" fn xcpc_native_set_kiosk_hook(enable: u32) -> u32 {
    let flag = enable != 0;
    KIOSK_HOOK_ENABLED.store(flag, Ordering::Relaxed);
    if flag { 1 } else { 0 }
}

#[no_mangle]
pub extern "C" fn xcpc_native_hardware_summary() -> *mut c_char {
    let json = build_hardware_summary_json();
    CString::new(json).unwrap().into_raw()
}

#[no_mangle]
pub extern "C" fn xcpc_native_free_string(ptr: *mut c_char) {
    if !ptr.is_null() {
        unsafe {
            let _ = CString::from_raw(ptr);
        }
    }
}
