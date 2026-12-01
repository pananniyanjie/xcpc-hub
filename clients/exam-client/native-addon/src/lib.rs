use std::ffi::CString;
use std::os::raw::c_char;

#[cfg(target_os = "windows")]
extern "system" {
    fn GetDriveTypeA(lp_root_path_name: *const u8) -> u32;
}

const DRIVE_REMOVABLE: u32 = 2;

/// Scans A:\..Z:\ using standard Windows user-mode Win32 API (no kernel driver required)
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

/// Builds a deterministic JSON summary of local host capabilities and removable USB drives.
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

    format!(
        "{{\"version\":\"2.0.0\",\"hostname\":\"{}\",\"os\":\"{}\",\"arch\":\"{}\",\"cpu_threads\":{},\"removable_drives\":[{}],\"driver_mode\":\"user_mode_only\"}}",
        hostname.replace('"', ""),
        std::env::consts::OS,
        std::env::consts::ARCH,
        cpus,
        drives_json
    )
}

/// C-ABI entry point returning addon semantic version (caller frees via `xcpc_native_free_string`).
#[no_mangle]
pub extern "C" fn xcpc_native_version() -> *mut c_char {
    CString::new("2.0.0").unwrap().into_raw()
}

/// C-ABI entry point returning count of mounted removable USB storage volumes.
#[no_mangle]
pub extern "C" fn xcpc_native_usb_storage_count() -> u32 {
    list_removable_drives().len() as u32
}

/// C-ABI entry point returning JSON hardware & USB summary (caller frees via `xcpc_native_free_string`).
#[no_mangle]
pub extern "C" fn xcpc_native_hardware_summary() -> *mut c_char {
    let json = build_hardware_summary_json();
    CString::new(json).unwrap().into_raw()
}

/// Frees a C string allocated by this native addon.
#[no_mangle]
pub extern "C" fn xcpc_native_free_string(ptr: *mut c_char) {
    if !ptr.is_null() {
        unsafe {
            let _ = CString::from_raw(ptr);
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::ffi::CStr;

    #[test]
    fn test_hardware_summary_and_c_abi_roundtrip() {
        let summary = build_hardware_summary_json();
        assert!(summary.contains("\"version\":\"2.0.0\""));
        assert!(summary.contains("\"driver_mode\":\"user_mode_only\""));

        let ptr = xcpc_native_hardware_summary();
        assert!(!ptr.is_null());
        let cstr = unsafe { CStr::from_ptr(ptr) }.to_str().unwrap().to_string();
        xcpc_native_free_string(ptr);
        assert_eq!(cstr, summary);

        let vptr = xcpc_native_version();
        let ver = unsafe { CStr::from_ptr(vptr) }.to_str().unwrap().to_string();
        xcpc_native_free_string(vptr);
        assert_eq!(ver, "2.0.0");

        let _usb_cnt = xcpc_native_usb_storage_count();
    }
}
