//! Native Windows System Tray & Password-Protected Debug Console for `xcpc-launcher.exe`.
//!
//! - Runs silently in the background with a system tray icon.
//! - Holding `Shift` + double-clicking the tray icon prompts for the client unlock password
//!   (verified against `POST /api/v1/proctor/verify-super-pass` with offline fallback).
//! - Unlocking opens a native Debug & Operations window showing live logs and common actions:
//!   Restart Client, Stop Client, NTP Sync, Open Data Dir, Hide to Tray, Exit Launcher.

use std::sync::{Arc, Mutex};

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum DebugAction {
    RestartClient,
    StopClient,
    SyncNtp,
    OpenDataDir,
    ExitLauncher,
}

#[derive(Clone)]
pub struct SharedLogBuffer {
    lines: Arc<Mutex<Vec<String>>>,
}

impl SharedLogBuffer {
    pub fn new() -> Self {
        Self {
            lines: Arc::new(Mutex::new(Vec::with_capacity(256))),
        }
    }

    pub fn push(&self, line: impl Into<String>) {
        let s = line.into();
        if let Ok(mut guard) = self.lines.lock() {
            if guard.len() >= 500 {
                let drain = guard.len() - 400;
                guard.drain(0..drain);
            }
            guard.push(s);
        }
    }

    pub fn snapshot_crlf(&self) -> String {
        if let Ok(guard) = self.lines.lock() {
            guard.join("\r\n")
        } else {
            String::new()
        }
    }
}

pub struct TrayCallbacks {
    pub title: String,
    pub role: String,
    pub logs: SharedLogBuffer,
    pub verify_password: Box<dyn Fn(&str) -> bool + Send + Sync>,
    pub on_action: Box<dyn Fn(DebugAction) + Send + Sync>,
}

#[cfg(not(windows))]
pub fn run_tray_event_loop(_cb: TrayCallbacks) {
    // Non-Windows platforms stay running until SIGTERM/SIGINT
    loop {
        std::thread::sleep(std::time::Duration::from_secs(3600));
    }
}

#[cfg(not(windows))]
pub fn request_exit_tray() {
    std::process::exit(0);
}

#[cfg(windows)]
pub fn run_tray_event_loop(cb: TrayCallbacks) {
    win32_impl::run(cb);
}

#[cfg(windows)]
pub fn request_exit_tray() {
    win32_impl::request_exit();
}

#[cfg(windows)]
mod win32_impl {
    use super::{DebugAction, TrayCallbacks};
    use std::ffi::c_void;
    use std::ptr::{null, null_mut};
    use std::sync::OnceLock;

    type HWND = *mut c_void;
    type HINSTANCE = *mut c_void;
    type HICON = *mut c_void;
    type HCURSOR = *mut c_void;
    type HBRUSH = *mut c_void;
    type HMENU = *mut c_void;
    type WPARAM = usize;
    type LPARAM = isize;
    type LRESULT = isize;
    type UINT = u32;
    type DWORD = u32;
    type BOOL = i32;
    type ATOM = u16;
    type WNDPROC = unsafe extern "system" fn(HWND, UINT, WPARAM, LPARAM) -> LRESULT;

    const WM_DESTROY: UINT = 0x0002;
    const WM_CLOSE: UINT = 0x0010;
    const WM_COMMAND: UINT = 0x0111;
    const WM_TIMER: UINT = 0x0113;
    const WM_LBUTTONDBLCLK: UINT = 0x0203;
    const WM_APP_TRAY: UINT = 0x8001;
    const WM_APP_FORCE_EXIT: UINT = 0x8002;

    const VK_SHIFT: i32 = 0x10;

    const SW_HIDE: i32 = 0;
    const SW_SHOW: i32 = 5;
    const SW_RESTORE: i32 = 9;

    const WS_OVERLAPPEDWINDOW: DWORD = 0x00CF0000;
    const WS_CAPTION: DWORD = 0x00C00000;
    const WS_SYSMENU: DWORD = 0x00080000;
    const WS_CHILD: DWORD = 0x40000000;
    const WS_VISIBLE: DWORD = 0x10000000;
    const WS_BORDER: DWORD = 0x00800000;
    const WS_VSCROLL: DWORD = 0x00200000;
    const WS_TABSTOP: DWORD = 0x00010000;

    const ES_MULTILINE: DWORD = 0x0004;
    const ES_PASSWORD: DWORD = 0x0020;
    const ES_AUTOVSCROLL: DWORD = 0x0040;
    const ES_AUTOHSCROLL: DWORD = 0x0080;
    const ES_READONLY: DWORD = 0x0800;

    const BS_DEFPUSHBUTTON: DWORD = 0x0001;
    const BS_PUSHBUTTON: DWORD = 0x0000;

    const EM_SETSEL: UINT = 0x00B1;
    const EM_SCROLLCARET: UINT = 0x00B7;

    const NIM_ADD: DWORD = 0x00000000;
    const NIM_DELETE: DWORD = 0x00000002;
    const NIF_MESSAGE: UINT = 0x00000001;
    const NIF_ICON: UINT = 0x00000002;
    const NIF_TIP: UINT = 0x00000004;
    const NIF_INFO: UINT = 0x00000010;

    const IDI_SHIELD: *const u16 = 32518 as *const u16;
    const IDC_ARROW: *const u16 = 32512 as *const u16;
    const COLOR_BTNFACE: isize = 15;
    const MB_ICONWARNING: UINT = 0x00000030;
    const MB_ICONINFORMATION: UINT = 0x00000040;

    const ID_BTN_RESTART: usize = 1001;
    const ID_BTN_STOP: usize = 1002;
    const ID_BTN_NTP: usize = 1003;
    const ID_BTN_DIR: usize = 1004;
    const ID_BTN_HIDE: usize = 1005;
    const ID_BTN_EXIT: usize = 1006;

    const ID_PASS_EDIT: usize = 2001;
    const ID_PASS_OK: usize = 2002;
    const ID_PASS_CANCEL: usize = 2003;

    #[repr(C)]
    struct WNDCLASSW {
        style: UINT,
        lpfn_wnd_proc: WNDPROC,
        cb_cls_extra: i32,
        cb_wnd_extra: i32,
        h_instance: HINSTANCE,
        h_icon: HICON,
        h_cursor: HCURSOR,
        hbr_background: HBRUSH,
        lpsz_menu_name: *const u16,
        lpsz_class_name: *const u16,
    }

    #[repr(C)]
    struct POINT {
        x: i32,
        y: i32,
    }

    #[repr(C)]
    struct MSG {
        hwnd: HWND,
        message: UINT,
        w_param: WPARAM,
        l_param: LPARAM,
        time: DWORD,
        pt: POINT,
    }

    #[repr(C)]
    struct NOTIFYICONDATAW {
        cb_size: DWORD,
        hwnd: HWND,
        u_id: UINT,
        u_flags: UINT,
        u_callback_message: UINT,
        h_icon: HICON,
        sz_tip: [u16; 128],
        dw_state: DWORD,
        dw_state_mask: DWORD,
        sz_info: [u16; 256],
        u_timeout_or_version: UINT,
        sz_info_title: [u16; 64],
        dw_info_flags: DWORD,
    }

    #[link(name = "kernel32", kind = "raw-dylib")]
    extern "system" {
        fn GetModuleHandleW(lp_module_name: *const u16) -> HINSTANCE;
    }

    #[link(name = "user32", kind = "raw-dylib")]
    extern "system" {
        fn RegisterClassW(lp_wnd_class: *const WNDCLASSW) -> ATOM;
        fn CreateWindowExW(
            dw_ex_style: DWORD,
            lp_class_name: *const u16,
            lp_window_name: *const u16,
            dw_style: DWORD,
            x: i32,
            y: i32,
            n_width: i32,
            n_height: i32,
            h_wnd_parent: HWND,
            h_menu: HMENU,
            h_instance: HINSTANCE,
            lp_param: *mut c_void,
        ) -> HWND;
        fn DefWindowProcW(hwnd: HWND, msg: UINT, w_param: WPARAM, l_param: LPARAM) -> LRESULT;
        fn GetMessageW(lp_msg: *mut MSG, hwnd: HWND, min: UINT, max: UINT) -> BOOL;
        fn TranslateMessage(lp_msg: *const MSG) -> BOOL;
        fn DispatchMessageW(lp_msg: *const MSG) -> LRESULT;
        fn PostQuitMessage(n_exit_code: i32);
        fn ShowWindow(hwnd: HWND, n_cmd_show: i32) -> BOOL;
        fn SetForegroundWindow(hwnd: HWND) -> BOOL;
        fn DestroyWindow(hwnd: HWND) -> BOOL;
        fn SetWindowTextW(hwnd: HWND, lp_string: *const u16) -> BOOL;
        fn GetWindowTextW(hwnd: HWND, lp_string: *mut u16, n_max_count: i32) -> i32;
        fn SendMessageW(hwnd: HWND, msg: UINT, w_param: WPARAM, l_param: LPARAM) -> LRESULT;
        fn PostMessageW(hwnd: HWND, msg: UINT, w_param: WPARAM, l_param: LPARAM) -> BOOL;
        fn SetTimer(hwnd: HWND, n_id_event: usize, u_elapse: UINT, lp_timer_func: *const c_void) -> usize;
        fn GetAsyncKeyState(v_key: i32) -> i16;
        fn LoadIconW(h_instance: HINSTANCE, lp_icon_name: *const u16) -> HICON;
        fn LoadCursorW(h_instance: HINSTANCE, lp_cursor_name: *const u16) -> HCURSOR;
        fn MessageBoxW(hwnd: HWND, text: *const u16, caption: *const u16, u_type: UINT) -> i32;
        fn SetFocus(hwnd: HWND) -> HWND;
    }

    #[link(name = "shell32", kind = "raw-dylib")]
    extern "system" {
        fn Shell_NotifyIconW(dw_message: DWORD, lp_data: *mut NOTIFYICONDATAW) -> BOOL;
    }

    struct GlobalUi {
        cb: TrayCallbacks,
        debug_hwnd: usize,
        log_edit_hwnd: usize,
        pass_hwnd: usize,
        pass_edit_hwnd: usize,
        last_log_len: usize,
    }

    static UI: OnceLock<std::sync::Mutex<GlobalUi>> = OnceLock::new();

    fn wide(s: &str) -> Vec<u16> {
        s.encode_utf16().chain(std::iter::once(0)).collect()
    }

    fn copy_wide_fixed<const N: usize>(dst: &mut [u16; N], s: &str) {
        let mut i = 0;
        for ch in s.encode_utf16() {
            if i + 1 >= N {
                break;
            }
            dst[i] = ch;
            i += 1;
        }
        dst[i] = 0;
    }

    fn refresh_logs_in_ui() {
        if let Some(lock) = UI.get() {
            if let Ok(mut g) = lock.lock() {
                let text = g.cb.logs.snapshot_crlf();
                if text.len() != g.last_log_len && g.log_edit_hwnd != 0 {
                    g.last_log_len = text.len();
                    let w = wide(&text);
                    let edit = g.log_edit_hwnd as HWND;
                    unsafe {
                        SetWindowTextW(edit, w.as_ptr());
                        let len = w.len().saturating_sub(1);
                        SendMessageW(edit, EM_SETSEL, len, len as isize);
                        SendMessageW(edit, EM_SCROLLCARET, 0, 0);
                    }
                }
            }
        }
    }

    unsafe fn open_password_dialog(hinst: HINSTANCE, owner: HWND) {
        if let Some(lock) = UI.get() {
            if let Ok(mut g) = lock.lock() {
                if g.pass_hwnd != 0 {
                    ShowWindow(g.pass_hwnd as HWND, SW_RESTORE);
                    SetForegroundWindow(g.pass_hwnd as HWND);
                    if g.pass_edit_hwnd != 0 {
                        SetFocus(g.pass_edit_hwnd as HWND);
                    }
                    return;
                }
                let cls = wide("XcpcPassDlgClass");
                let title = wide("XCPC 启动器安全解锁");
                let hwnd = CreateWindowExW(
                    0,
                    cls.as_ptr(),
                    title.as_ptr(),
                    WS_CAPTION | WS_SYSMENU | WS_VISIBLE,
                    480,
                    320,
                    380,
                    165,
                    owner,
                    null_mut(),
                    hinst,
                    null_mut(),
                );
                if hwnd.is_null() {
                    return;
                }
                let static_cls = wide("STATIC");
                let lbl = wide("请输入客户端解锁密码（超级密码）以打开调试窗口：");
                CreateWindowExW(
                    0,
                    static_cls.as_ptr(),
                    lbl.as_ptr(),
                    WS_CHILD | WS_VISIBLE,
                    16,
                    14,
                    340,
                    22,
                    hwnd,
                    null_mut(),
                    hinst,
                    null_mut(),
                );
                let edit_cls = wide("EDIT");
                let edit = CreateWindowExW(
                    0,
                    edit_cls.as_ptr(),
                    wide("").as_ptr(),
                    WS_CHILD | WS_VISIBLE | WS_BORDER | WS_TABSTOP | ES_PASSWORD | ES_AUTOHSCROLL,
                    16,
                    42,
                    332,
                    26,
                    hwnd,
                    ID_PASS_EDIT as HMENU,
                    hinst,
                    null_mut(),
                );
                let btn_cls = wide("BUTTON");
                CreateWindowExW(
                    0,
                    btn_cls.as_ptr(),
                    wide("解锁并打开调试窗口").as_ptr(),
                    WS_CHILD | WS_VISIBLE | WS_TABSTOP | BS_DEFPUSHBUTTON,
                    82,
                    82,
                    155,
                    30,
                    hwnd,
                    ID_PASS_OK as HMENU,
                    hinst,
                    null_mut(),
                );
                CreateWindowExW(
                    0,
                    btn_cls.as_ptr(),
                    wide("取消").as_ptr(),
                    WS_CHILD | WS_VISIBLE | WS_TABSTOP | BS_PUSHBUTTON,
                    248,
                    82,
                    100,
                    30,
                    hwnd,
                    ID_PASS_CANCEL as HMENU,
                    hinst,
                    null_mut(),
                );
                g.pass_hwnd = hwnd as usize;
                g.pass_edit_hwnd = edit as usize;
                ShowWindow(hwnd, SW_SHOW);
                SetForegroundWindow(hwnd);
                SetFocus(edit);
            }
        }
    }

    unsafe extern "system" fn pass_wnd_proc(
        hwnd: HWND,
        msg: UINT,
        w_param: WPARAM,
        l_param: LPARAM,
    ) -> LRESULT {
        match msg {
            WM_COMMAND => {
                let id = w_param & 0xFFFF;
                if id == ID_PASS_OK {
                    let mut buf = [0u16; 128];
                    let mut debug_to_show: usize = 0;
                    let mut ok = false;
                    if let Some(lock) = UI.get() {
                        if let Ok(g) = lock.lock() {
                            if g.pass_edit_hwnd != 0 {
                                let n = GetWindowTextW(g.pass_edit_hwnd as HWND, buf.as_mut_ptr(), 127);
                                let entered = String::from_utf16_lossy(&buf[..n.max(0) as usize]);
                                ok = (g.cb.verify_password)(entered.trim());
                                debug_to_show = g.debug_hwnd;
                            }
                        }
                    }
                    if ok {
                        DestroyWindow(hwnd);
                        refresh_logs_in_ui();
                        if debug_to_show != 0 {
                            ShowWindow(debug_to_show as HWND, SW_RESTORE);
                            SetForegroundWindow(debug_to_show as HWND);
                        }
                    } else {
                        let m = wide("解锁密码错误，请重试！");
                        let c = wide("鉴权失败");
                        MessageBoxW(hwnd, m.as_ptr(), c.as_ptr(), MB_ICONWARNING);
                    }
                    return 0;
                } else if id == ID_PASS_CANCEL {
                    DestroyWindow(hwnd);
                    return 0;
                }
            }
            WM_APP_FORCE_EXIT => {
                let mut nid: NOTIFYICONDATAW = std::mem::zeroed();
                nid.cb_size = std::mem::size_of::<NOTIFYICONDATAW>() as DWORD;
                nid.hwnd = hwnd;
                nid.u_id = 1;
                Shell_NotifyIconW(NIM_DELETE, &mut nid);
                PostQuitMessage(0);
                return 0;
            }
            WM_CLOSE => {
                DestroyWindow(hwnd);
                return 0;
            }
            WM_DESTROY => {
                if let Some(lock) = UI.get() {
                    if let Ok(mut g) = lock.lock() {
                        g.pass_hwnd = 0;
                        g.pass_edit_hwnd = 0;
                    }
                }
                return 0;
            }
            _ => {}
        }
        DefWindowProcW(hwnd, msg, w_param, l_param)
    }

    unsafe extern "system" fn debug_wnd_proc(
        hwnd: HWND,
        msg: UINT,
        w_param: WPARAM,
        l_param: LPARAM,
    ) -> LRESULT {
        match msg {
            WM_APP_TRAY => {
                if (l_param as UINT) == WM_LBUTTONDBLCLK {
                    let shift_down = (GetAsyncKeyState(VK_SHIFT) as u16 & 0x8000) != 0;
                    if shift_down {
                        let hinst = GetModuleHandleW(null());
                        open_password_dialog(hinst, hwnd);
                    }
                }
                return 0;
            }
            WM_TIMER => {
                refresh_logs_in_ui();
                return 0;
            }
            WM_COMMAND => {
                let id = w_param & 0xFFFF;
                let action = match id {
                    ID_BTN_RESTART => Some(DebugAction::RestartClient),
                    ID_BTN_STOP => Some(DebugAction::StopClient),
                    ID_BTN_NTP => Some(DebugAction::SyncNtp),
                    ID_BTN_DIR => Some(DebugAction::OpenDataDir),
                    ID_BTN_HIDE => {
                        ShowWindow(hwnd, SW_HIDE);
                        None
                    }
                    ID_BTN_EXIT => Some(DebugAction::ExitLauncher),
                    _ => None,
                };
                if let Some(act) = action {
                    if let Some(lock) = UI.get() {
                        if let Ok(g) = lock.lock() {
                            (g.cb.on_action)(act);
                        }
                    }
                    refresh_logs_in_ui();
                    if act == DebugAction::ExitLauncher {
                        let mut nid: NOTIFYICONDATAW = std::mem::zeroed();
                        nid.cb_size = std::mem::size_of::<NOTIFYICONDATAW>() as DWORD;
                        nid.hwnd = hwnd;
                        nid.u_id = 1;
                        Shell_NotifyIconW(NIM_DELETE, &mut nid);
                        PostQuitMessage(0);
                    }
                }
                return 0;
            }
            WM_APP_FORCE_EXIT => {
                let mut nid: NOTIFYICONDATAW = std::mem::zeroed();
                nid.cb_size = std::mem::size_of::<NOTIFYICONDATAW>() as DWORD;
                nid.hwnd = hwnd;
                nid.u_id = 1;
                Shell_NotifyIconW(NIM_DELETE, &mut nid);
                PostQuitMessage(0);
                return 0;
            }
            WM_CLOSE => {
                // Closing the debug window only hides it back to tray (never kills background launcher!)
                ShowWindow(hwnd, SW_HIDE);
                return 0;
            }
            WM_DESTROY => {
                PostQuitMessage(0);
                return 0;
            }
            _ => {}
        }
        DefWindowProcW(hwnd, msg, w_param, l_param)
    }

    pub fn request_exit() {
        if let Some(m) = UI.get() {
            if let Ok(guard) = m.lock() {
                if guard.debug_hwnd != 0 {
                    unsafe {
                        PostMessageW(guard.debug_hwnd as HWND, WM_APP_FORCE_EXIT, 0, 0);
                    }
                    return;
                }
            }
        }
        std::process::exit(0);
    }

    pub fn run(cb: TrayCallbacks) {
        unsafe {
            let hinst = GetModuleHandleW(null());
            let icon = LoadIconW(null_mut(), IDI_SHIELD);
            let cursor = LoadCursorW(null_mut(), IDC_ARROW);

            let dbg_cls = wide("XcpcLauncherDebugClass");
            let wc = WNDCLASSW {
                style: 0,
                lpfn_wnd_proc: debug_wnd_proc,
                cb_cls_extra: 0,
                cb_wnd_extra: 0,
                h_instance: hinst,
                h_icon: icon,
                h_cursor: cursor,
                hbr_background: (COLOR_BTNFACE + 1) as HBRUSH,
                lpsz_menu_name: null(),
                lpsz_class_name: dbg_cls.as_ptr(),
            };
            RegisterClassW(&wc);

            let pass_cls = wide("XcpcPassDlgClass");
            let pwc = WNDCLASSW {
                style: 0,
                lpfn_wnd_proc: pass_wnd_proc,
                cb_cls_extra: 0,
                cb_wnd_extra: 0,
                h_instance: hinst,
                h_icon: icon,
                h_cursor: cursor,
                hbr_background: (COLOR_BTNFACE + 1) as HBRUSH,
                lpsz_menu_name: null(),
                lpsz_class_name: pass_cls.as_ptr(),
            };
            RegisterClassW(&pwc);

            let win_title = wide(&format!("{} — 调试与运维控制台", cb.title));
            let hwnd = CreateWindowExW(
                0,
                dbg_cls.as_ptr(),
                win_title.as_ptr(),
                WS_OVERLAPPEDWINDOW,
                160,
                120,
                820,
                540,
                null_mut(),
                null_mut(),
                hinst,
                null_mut(),
            );
            if hwnd.is_null() {
                return;
            }

            // Action Buttons Toolbar
            let btn_cls = wide("BUTTON");
            let buttons: &[(usize, &str, i32, i32)] = &[
                (ID_BTN_RESTART, "重新拉起客户端", 14, 118),
                (ID_BTN_STOP, "停止子进程", 140, 96),
                (ID_BTN_NTP, "立即 NTP 校时", 244, 110),
                (ID_BTN_DIR, "打开运行目录", 362, 108),
                (ID_BTN_HIDE, "隐藏到托盘", 478, 96),
                (ID_BTN_EXIT, "彻底退出启动器", 582, 120),
            ];
            for &(id, label, x, w) in buttons {
                CreateWindowExW(
                    0,
                    btn_cls.as_ptr(),
                    wide(label).as_ptr(),
                    WS_CHILD | WS_VISIBLE | WS_TABSTOP | BS_PUSHBUTTON,
                    x,
                    12,
                    w,
                    30,
                    hwnd,
                    id as HMENU,
                    hinst,
                    null_mut(),
                );
            }

            // Live Log Viewer Edit Box
            let edit_cls = wide("EDIT");
            let log_edit = CreateWindowExW(
                0,
                edit_cls.as_ptr(),
                wide("").as_ptr(),
                WS_CHILD | WS_VISIBLE | WS_BORDER | WS_VSCROLL | ES_MULTILINE | ES_AUTOVSCROLL | ES_READONLY,
                14,
                52,
                776,
                436,
                hwnd,
                null_mut(),
                hinst,
                null_mut(),
            );

            // Register System Tray Icon
            let mut nid: NOTIFYICONDATAW = std::mem::zeroed();
            nid.cb_size = std::mem::size_of::<NOTIFYICONDATAW>() as DWORD;
            nid.hwnd = hwnd;
            nid.u_id = 1;
            nid.u_flags = NIF_MESSAGE | NIF_ICON | NIF_TIP | NIF_INFO;
            nid.u_callback_message = WM_APP_TRAY;
            nid.h_icon = icon;
            copy_wide_fixed(
                &mut nid.sz_tip,
                &format!("XCPC 启动器 ({}) · 按住 Shift 双击打开调试", cb.role),
            );
            copy_wide_fixed(&mut nid.sz_info_title, "XCPC-Hub 启动器后台运行中");
            copy_wide_fixed(
                &mut nid.sz_info,
                &format!("角色: {} · 按住 Shift 双击托盘图标输入解锁密码可打开调试窗口", cb.role),
            );
            nid.dw_info_flags = MB_ICONINFORMATION;
            Shell_NotifyIconW(NIM_ADD, &mut nid);

            let _ = UI.set(std::sync::Mutex::new(GlobalUi {
                cb,
                debug_hwnd: hwnd as usize,
                log_edit_hwnd: log_edit as usize,
                pass_hwnd: 0,
                pass_edit_hwnd: 0,
                last_log_len: 0,
            }));

            // Keep hidden initially; refresh logs every 1000ms
            ShowWindow(hwnd, SW_HIDE);
            SetTimer(hwnd, 1, 1000, null());

            let mut msg: MSG = std::mem::zeroed();
            while GetMessageW(&mut msg, null_mut(), 0, 0) > 0 {
                TranslateMessage(&msg);
                DispatchMessageW(&msg);
            }
        }
    }
}
