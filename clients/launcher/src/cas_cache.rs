//! CAS (Content-Addressed Storage) chunk cache, delta manifest verifier, offline fallback
//! (`manifest.cache.json`), and atomic directory assembler.

use std::collections::{BTreeMap, HashSet};
use std::fs::{self, File};
use std::io::{Read, Write};
use std::path::{Path, PathBuf};
use std::time::Duration;

use crate::http_lite::http_get;
use crate::json::JsonValue;
use crate::sha256::{hmac_sha256_hex, is_valid_sha256_hex, sha256_file_hex, sha256_hex, Sha256};

pub const SUPPORTED_ROLES: [&str; 6] = [
    "exam-client",
    "screen-client",
    "balloon-client",
    "print-client",
    "command-client",
    "live-client",
];

pub fn is_supported_role(role: &str) -> bool {
    SUPPORTED_ROLES.contains(&role)
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ChunkMeta {
    pub index: usize,
    pub sha256: String,
    pub size: usize,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct FileEntry {
    pub rel_path: String,
    pub size: u64,
    pub sha256: String,
    pub chunks: Vec<ChunkMeta>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct PackageManifest {
    pub app_id: String,
    pub version: String,
    pub platform: String,
    pub entry_exe: String,
    pub total_size: u64,
    pub chunk_size: usize,
    pub files: Vec<FileEntry>,
    pub published_at: String,
    pub signature: String,
}

impl PackageManifest {
    pub fn from_json_str(raw: &str) -> Result<Self, String> {
        let v = JsonValue::parse(raw)?;
        Self::from_json_value(&v)
    }

    pub fn from_json_value(v: &JsonValue) -> Result<Self, String> {
        let app_id = v
            .get("app_id")
            .and_then(|x| x.as_str())
            .ok_or_else(|| "manifest missing app_id".to_string())?
            .to_string();
        let version = v
            .get("version")
            .and_then(|x| x.as_str())
            .unwrap_or("0.0.0")
            .to_string();
        let platform = v
            .get("platform")
            .and_then(|x| x.as_str())
            .unwrap_or("windows-amd64")
            .to_string();
        let entry_exe = v
            .get("entry_exe")
            .and_then(|x| x.as_str())
            .ok_or_else(|| "manifest missing entry_exe".to_string())?
            .to_string();
        let total_size = v.get("total_size").and_then(|x| x.as_u64()).unwrap_or(0);
        let chunk_size = v
            .get("chunk_size")
            .and_then(|x| x.as_u64())
            .unwrap_or(2 * 1024 * 1024) as usize;
        let published_at = v
            .get("published_at")
            .and_then(|x| x.as_str())
            .unwrap_or("")
            .to_string();
        let signature = v
            .get("signature")
            .and_then(|x| x.as_str())
            .unwrap_or("")
            .to_string();

        let files_arr = v
            .get("files")
            .and_then(|x| x.as_array())
            .ok_or_else(|| "manifest missing files array".to_string())?;

        let mut files = Vec::with_capacity(files_arr.len());
        for f_val in files_arr {
            let rel_path = f_val
                .get("rel_path")
                .and_then(|x| x.as_str())
                .ok_or_else(|| "file entry missing rel_path".to_string())?
                .to_string();
            let size = f_val.get("size").and_then(|x| x.as_u64()).unwrap_or(0);
            let sha256 = f_val
                .get("sha256")
                .and_then(|x| x.as_str())
                .ok_or_else(|| "file entry missing sha256".to_string())?
                .to_ascii_lowercase();

            let mut chunks = Vec::new();
            if let Some(c_arr) = f_val.get("chunks").and_then(|x| x.as_array()) {
                for c_val in c_arr {
                    let index = c_val.get("index").and_then(|x| x.as_u64()).unwrap_or(0) as usize;
                    let c_sha = c_val
                        .get("sha256")
                        .and_then(|x| x.as_str())
                        .ok_or_else(|| "chunk missing sha256".to_string())?
                        .to_ascii_lowercase();
                    let c_size = c_val.get("size").and_then(|x| x.as_u64()).unwrap_or(0) as usize;
                    chunks.push(ChunkMeta {
                        index,
                        sha256: c_sha,
                        size: c_size,
                    });
                }
            }
            chunks.sort_by_key(|c| c.index);
            files.push(FileEntry {
                rel_path,
                size,
                sha256,
                chunks,
            });
        }

        Ok(Self {
            app_id,
            version,
            platform,
            entry_exe,
            total_size,
            chunk_size,
            files,
            published_at,
            signature,
        })
    }

    pub fn to_json_string(&self) -> String {
        let mut root = BTreeMap::new();
        root.insert("app_id".to_string(), JsonValue::Str(self.app_id.clone()));
        root.insert("version".to_string(), JsonValue::Str(self.version.clone()));
        root.insert("platform".to_string(), JsonValue::Str(self.platform.clone()));
        root.insert(
            "entry_exe".to_string(),
            JsonValue::Str(self.entry_exe.clone()),
        );
        root.insert(
            "total_size".to_string(),
            JsonValue::Number(self.total_size as f64),
        );
        root.insert(
            "chunk_size".to_string(),
            JsonValue::Number(self.chunk_size as f64),
        );
        root.insert(
            "published_at".to_string(),
            JsonValue::Str(self.published_at.clone()),
        );
        root.insert(
            "signature".to_string(),
            JsonValue::Str(self.signature.clone()),
        );

        let files_json: Vec<JsonValue> = self
            .files
            .iter()
            .map(|f| {
                let mut fm = BTreeMap::new();
                fm.insert("rel_path".to_string(), JsonValue::Str(f.rel_path.clone()));
                fm.insert("size".to_string(), JsonValue::Number(f.size as f64));
                fm.insert("sha256".to_string(), JsonValue::Str(f.sha256.clone()));
                let chunks_json: Vec<JsonValue> = f
                    .chunks
                    .iter()
                    .map(|c| {
                        let mut cm = BTreeMap::new();
                        cm.insert("index".to_string(), JsonValue::Number(c.index as f64));
                        cm.insert("sha256".to_string(), JsonValue::Str(c.sha256.clone()));
                        cm.insert("size".to_string(), JsonValue::Number(c.size as f64));
                        JsonValue::Object(cm)
                    })
                    .collect();
                fm.insert("chunks".to_string(), JsonValue::Array(chunks_json));
                JsonValue::Object(fm)
            })
            .collect();
        root.insert("files".to_string(), JsonValue::Array(files_json));
        JsonValue::Object(root).to_json_string()
    }

    /// Computes HMAC-SHA256 signature matching `server/internal/p2p/cas_tracker.go:signManifest`.
    pub fn compute_hmac_signature(&self, secret: &[u8]) -> String {
        let mut msg = format!(
            "{}|{}|{}|{}|{}",
            self.app_id, self.version, self.total_size, self.published_at, self.entry_exe
        )
        .into_bytes();
        for f in &self.files {
            msg.extend_from_slice(f.rel_path.as_bytes());
            msg.push(b':');
            msg.extend_from_slice(f.sha256.as_bytes());
        }
        hmac_sha256_hex(secret, &msg)
    }

    pub fn verify_hmac_signature(&self, secret: &[u8]) -> bool {
        if self.signature.is_empty() || secret.is_empty() {
            return false;
        }
        let expected = self.compute_hmac_signature(secret);
        constant_time_eq_ascii_ignore_case(expected.as_bytes(), self.signature.as_bytes())
    }

    /// Verifies that the assembled entry executable is explicitly covered by the signed manifest
    /// and its on-disk SHA-256 matches the signed file digest.
    pub fn verify_entry_executable(&self, entry_path: &Path) -> Result<(), String> {
        let norm_entry = self.entry_exe.replace('\\', "/");
        if norm_entry.is_empty() || norm_entry.starts_with('/') || norm_entry.contains("..") {
            return Err(format!("invalid entry_exe path in manifest: '{}'", self.entry_exe));
        }
        let entry_meta = self
            .files
            .iter()
            .find(|f| f.rel_path.replace('\\', "/") == norm_entry)
            .ok_or_else(|| format!("entry_exe '{}' not listed in signed manifest files", self.entry_exe))?;

        let (actual_sha, actual_size) = sha256_file_hex(entry_path)
            .map_err(|e| format!("failed to hash entry_exe {:?}: {}", entry_path, e))?;
        if actual_size != entry_meta.size || !actual_sha.eq_ignore_ascii_case(&entry_meta.sha256) {
            return Err(format!(
                "entry_exe integrity mismatch: expected sha256={} size={}, got sha256={} size={}",
                entry_meta.sha256, entry_meta.size, actual_sha, actual_size
            ));
        }
        Ok(())
    }

    /// Returns unique chunks required by this manifest in deterministic order.
    pub fn unique_chunks(&self) -> Vec<ChunkMeta> {
        let mut seen = HashSet::new();
        let mut out = Vec::new();
        for f in &self.files {
            for c in &f.chunks {
                if seen.insert(c.sha256.clone()) {
                    out.push(c.clone());
                }
            }
        }
        out
    }
}

#[derive(Debug, Clone)]
pub struct ManifestResolution {
    pub manifest: PackageManifest,
    pub offline_cached: bool,
}

#[derive(Debug, Clone)]
pub struct CasCache {
    base_dir: PathBuf,
    chunks_dir: PathBuf,
}

pub fn active_manifest_sign_key() -> Vec<u8> {
    if let Ok(v) = std::env::var("XCPC_MANIFEST_SIGN_KEY") {
        let trimmed = v.trim();
        if !trimmed.is_empty() {
            return trimmed.as_bytes().to_vec();
        }
    }
    if let Some(built_in) = option_env!("XCPC_MANIFEST_SIGN_KEY") {
        if !built_in.trim().is_empty() {
            return built_in.trim().as_bytes().to_vec();
        }
    }
    b"xcpc-p2p-manifest-secret-2026".to_vec()
}

fn constant_time_eq_ascii_ignore_case(a: &[u8], b: &[u8]) -> bool {
    if a.len() != b.len() {
        return false;
    }
    let mut diff = 0u8;
    for (&x, &y) in a.iter().zip(b.iter()) {
        diff |= x.to_ascii_lowercase() ^ y.to_ascii_lowercase();
    }
    diff == 0
}

impl CasCache {
    pub fn new(base_dir: impl AsRef<Path>) -> Result<Self, String> {
        let base_dir = base_dir.as_ref().to_path_buf();
        let chunks_dir = base_dir.join("cache").join("chunks");
        fs::create_dir_all(&chunks_dir)
            .map_err(|e| format!("create cache/chunks dir failed: {}", e))?;
        Ok(Self {
            base_dir,
            chunks_dir,
        })
    }

    pub fn base_dir(&self) -> &Path {
        &self.base_dir
    }

    pub fn chunks_dir(&self) -> &Path {
        &self.chunks_dir
    }

    pub fn app_install_dir(&self, role: &str) -> PathBuf {
        self.base_dir.join("apps").join(sanitize_segment(role))
    }

    pub fn manifest_cache_path(&self, role: &str) -> PathBuf {
        self.base_dir
            .join("cache")
            .join("manifests")
            .join(sanitize_segment(role))
            .join("manifest.cache.json")
    }

    pub fn root_manifest_cache_path(&self) -> PathBuf {
        self.base_dir.join("manifest.cache.json")
    }

    pub fn chunk_path(&self, sha256_hex_str: &str) -> Result<PathBuf, String> {
        let norm = sha256_hex_str.trim().to_ascii_lowercase();
        if !is_valid_sha256_hex(&norm) {
            return Err(format!("invalid chunk sha256 '{}'", sha256_hex_str));
        }
        Ok(self.chunks_dir.join(norm))
    }

    /// Checks whether chunk exists in local `cache/chunks/<sha256>` AND passes SHA-256 integrity check.
    pub fn has_valid_chunk(&self, sha256_expected: &str, expected_size: Option<usize>) -> bool {
        let path = match self.chunk_path(sha256_expected) {
            Ok(p) => p,
            Err(_) => return false,
        };
        let meta = match fs::metadata(&path) {
            Ok(m) if m.is_file() => m,
            _ => return false,
        };
        if let Some(sz) = expected_size {
            if sz > 0 && meta.len() != sz as u64 {
                return false;
            }
        }
        match sha256_file_hex(&path) {
            Ok((actual_hex, _)) => actual_hex.eq_ignore_ascii_case(sha256_expected),
            Err(_) => false,
        }
    }

    /// Stores a downloaded chunk after strictly verifying its SHA-256 digest.
    pub fn put_chunk(&self, expected_sha256: &str, data: &[u8]) -> Result<PathBuf, String> {
        let norm = expected_sha256.trim().to_ascii_lowercase();
        let target = self.chunk_path(&norm)?;
        let actual = sha256_hex(data);
        if actual != norm {
            return Err(format!(
                "chunk SHA-256 mismatch: expected {}, got {}",
                norm, actual
            ));
        }

        let pid = std::process::id();
        let tid = format!("{:?}", std::thread::current().id());
        let clean_tid: String = tid.chars().filter(|c| c.is_ascii_alphanumeric()).collect();
        let tmp_path = self
            .chunks_dir
            .join(format!("{}.{}.{}.tmp", norm, pid, clean_tid));

        {
            let mut f = File::create(&tmp_path)
                .map_err(|e| format!("create temp chunk failed: {}", e))?;
            f.write_all(data)
                .map_err(|e| format!("write temp chunk failed: {}", e))?;
            let _ = f.sync_all();
        }

        if let Err(e) = fs::rename(&tmp_path, &target) {
            // On Windows, concurrent writer may already have placed identical verified content
            if target.exists() {
                let _ = fs::remove_file(&tmp_path);
            } else {
                return Err(format!("atomic rename chunk failed: {}", e));
            }
        }
        Ok(target)
    }

    pub fn read_chunk(&self, sha256_expected: &str) -> Result<Vec<u8>, String> {
        let path = self.chunk_path(sha256_expected)?;
        let mut f = File::open(&path).map_err(|e| format!("open chunk failed: {}", e))?;
        let mut buf = Vec::new();
        f.read_to_end(&mut buf)
            .map_err(|e| format!("read chunk failed: {}", e))?;
        let actual = sha256_hex(&buf);
        if !actual.eq_ignore_ascii_case(sha256_expected) {
            return Err("corrupted local chunk detected on read".to_string());
        }
        Ok(buf)
    }

    /// Lists all valid SHA-256 chunk hashes currently stored in `cache/chunks/`.
    pub fn list_cached_chunks(&self) -> Vec<String> {
        let mut hashes = Vec::new();
        if let Ok(entries) = fs::read_dir(&self.chunks_dir) {
            for entry in entries.flatten() {
                if let Some(name) = entry.file_name().to_str() {
                    if is_valid_sha256_hex(name) {
                        hashes.push(name.to_ascii_lowercase());
                    }
                }
            }
        }
        hashes.sort();
        hashes
    }

    /// Computes delta: returns only chunks missing or corrupted in `cache/chunks/<sha256>`.
    pub fn diff_missing_chunks(&self, manifest: &PackageManifest) -> Vec<ChunkMeta> {
        manifest
            .unique_chunks()
            .into_iter()
            .filter(|c| !self.has_valid_chunk(&c.sha256, Some(c.size)))
            .collect()
    }

    pub fn save_manifest_cache(&self, role: &str, manifest: &PackageManifest) -> Result<(), String> {
        let raw = manifest.to_json_string();

        let role_cache = self.manifest_cache_path(role);
        if let Some(parent) = role_cache.parent() {
            fs::create_dir_all(parent)
                .map_err(|e| format!("mkdir manifest cache dir failed: {}", e))?;
        }
        atomic_write_bytes(&role_cache, raw.as_bytes())?;

        // Also mirror to `<base_dir>/manifest.cache.json` and `<app_dir>/manifest.cache.json`
        // so single-role deployments can inspect `manifest.cache.json` directly.
        let _ = atomic_write_bytes(&self.root_manifest_cache_path(), raw.as_bytes());
        let app_dir = self.app_install_dir(role);
        if fs::create_dir_all(&app_dir).is_ok() {
            let _ = atomic_write_bytes(&app_dir.join("manifest.cache.json"), raw.as_bytes());
        }
        Ok(())
    }

    pub fn load_manifest_cache(&self, role: &str) -> Result<PackageManifest, String> {
        let sign_key = active_manifest_sign_key();
        let candidates = [
            self.manifest_cache_path(role),
            self.app_install_dir(role).join("manifest.cache.json"),
            self.root_manifest_cache_path(),
        ];

        for path in &candidates {
            if let Ok(raw) = fs::read_to_string(path) {
                if let Ok(pm) = PackageManifest::from_json_str(&raw) {
                    if !pm.verify_hmac_signature(&sign_key) {
                        continue;
                    }
                    if pm.app_id == role || path != &self.root_manifest_cache_path() {
                        return Ok(pm);
                    }
                }
            }
        }
        Err(format!(
            "no valid signed local manifest.cache.json found for role '{}'",
            role
        ))
    }

    /// Resolves manifest from central server `GET /api/v1/p2p/manifests/{role}`.
    /// Enforces manifest signature verification BEFORE persisting cache or launching.
    /// Offline-First Continuity Invariant: if server is unreachable, returns 5xx/404, or times out,
    /// seamlessly falls back to verified `manifest.cache.json` so contestants launch uninterrupted!
    pub fn resolve_manifest(
        &self,
        server_url: &str,
        role: &str,
        timeout: Duration,
    ) -> Result<ManifestResolution, String> {
        self.resolve_manifest_for(server_url, role, "", "", timeout)
    }

    /// 同 `resolve_manifest`，并上报机房与设备编号，供服务端按机房灰度发布（P4 客户端分发）。
    pub fn resolve_manifest_for(
        &self,
        server_url: &str,
        role: &str,
        room_id: &str,
        client_id: &str,
        timeout: Duration,
    ) -> Result<ManifestResolution, String> {
        let sign_key = active_manifest_sign_key();
        let mut url = format!(
            "{}/api/v1/p2p/manifests/{}",
            server_url.trim_end_matches('/'),
            role
        );
        let mut q: Vec<String> = Vec::new();
        if !room_id.is_empty() && room_id != "room_default" {
            q.push(format!("room_id={}", crate::http_lite::url_encode_component(room_id)));
        }
        if !client_id.is_empty() {
            q.push(format!("client_id={}", crate::http_lite::url_encode_component(client_id)));
        }
        if !q.is_empty() {
            url.push('?');
            url.push_str(&q.join("&"));
        }
        match http_get(&url, timeout) {
            Ok(resp) if resp.status == 200 => {
                let text = resp.text()?;
                let manifest = PackageManifest::from_json_str(&text)?;
                if !manifest.verify_hmac_signature(&sign_key) {
                    return Err(format!(
                        "remote manifest signature verification failed for role '{}'",
                        role
                    ));
                }
                self.save_manifest_cache(role, &manifest)?;
                Ok(ManifestResolution {
                    manifest,
                    offline_cached: false,
                })
            }
            Ok(resp) => {
                let cached = self.load_manifest_cache(role).map_err(|cache_err| {
                    format!(
                        "remote manifest HTTP {} and offline cache unavailable: {}",
                        resp.status, cache_err
                    )
                })?;
                Ok(ManifestResolution {
                    manifest: cached,
                    offline_cached: true,
                })
            }
            Err(net_err) => {
                let cached = self.load_manifest_cache(role).map_err(|cache_err| {
                    format!(
                        "central server unreachable ({}) and offline cache unavailable ({})",
                        net_err, cache_err
                    )
                })?;
                Ok(ManifestResolution {
                    manifest: cached,
                    offline_cached: true,
                })
            }
        }
    }

    /// Reassembles all files in `manifest` into `target_dir` (defaults to `<base_dir>/apps/<role>`),
    /// skipping files already up-to-date on disk, verifying full-file SHA-256, and returning `entry_exe` path.
    pub fn assemble_to_dir(
        &self,
        manifest: &PackageManifest,
        target_dir: &Path,
    ) -> Result<PathBuf, String> {
        fs::create_dir_all(target_dir)
            .map_err(|e| format!("create target app dir failed: {}", e))?;

        for entry in &manifest.files {
            let safe_rel = sanitize_rel_path(&entry.rel_path)?;
            let dest_path = target_dir.join(&safe_rel);
            if let Some(parent) = dest_path.parent() {
                fs::create_dir_all(parent)
                    .map_err(|e| format!("create parent dir {:?} failed: {}", parent, e))?;
            }

            // Fast delta check: if destination file already matches size and SHA-256, keep untouched!
            if let Ok(meta) = fs::metadata(&dest_path) {
                if meta.is_file() && meta.len() == entry.size {
                    if let Ok((existing_sha, _)) = sha256_file_hex(&dest_path) {
                        if existing_sha.eq_ignore_ascii_case(&entry.sha256) {
                            continue;
                        }
                    }
                }
            }

            let tmp_dest = dest_path.with_extension("assembling.tmp");
            let mut out_file = File::create(&tmp_dest)
                .map_err(|e| format!("create {:?} failed: {}", tmp_dest, e))?;
            let mut file_hasher = Sha256::new();
            let mut written: u64 = 0;

            for chunk in &entry.chunks {
                let chunk_bytes = self.read_chunk(&chunk.sha256)?;
                file_hasher.update(&chunk_bytes);
                out_file
                    .write_all(&chunk_bytes)
                    .map_err(|e| format!("write {:?} failed: {}", tmp_dest, e))?;
                written += chunk_bytes.len() as u64;
            }
            let _ = out_file.sync_all();
            drop(out_file);

            let final_sha = file_hasher.finalize_hex();
            if written != entry.size || !final_sha.eq_ignore_ascii_case(&entry.sha256) {
                let _ = fs::remove_file(&tmp_dest);
                return Err(format!(
                    "assembled file '{}' verification failed (expected sha={}, size={}; got sha={}, size={})",
                    entry.rel_path, entry.sha256, entry.size, final_sha, written
                ));
            }

            if dest_path.exists() {
                let _ = fs::remove_file(&dest_path);
            }
            fs::rename(&tmp_dest, &dest_path)
                .map_err(|e| format!("finalize assembled file {:?} failed: {}", dest_path, e))?;
        }

        let entry_rel = sanitize_rel_path(&manifest.entry_exe)?;
        Ok(target_dir.join(entry_rel))
    }
}

fn atomic_write_bytes(dest: &Path, bytes: &[u8]) -> Result<(), String> {
    let tmp = dest.with_extension("cache.tmp");
    {
        let mut f = File::create(&tmp).map_err(|e| format!("create {:?} failed: {}", tmp, e))?;
        f.write_all(bytes)
            .map_err(|e| format!("write {:?} failed: {}", tmp, e))?;
        let _ = f.sync_all();
    }
    if dest.exists() {
        let _ = fs::remove_file(dest);
    }
    fs::rename(&tmp, dest).map_err(|e| format!("rename {:?} -> {:?} failed: {}", tmp, dest, e))
}

fn sanitize_segment(s: &str) -> String {
    s.chars()
        .map(|c| {
            if c.is_ascii_alphanumeric() || c == '-' || c == '_' {
                c
            } else {
                '_'
            }
        })
        .collect()
}

fn sanitize_rel_path(rel: &str) -> Result<PathBuf, String> {
    let normalized = rel.replace('\\', "/");
    let mut out = PathBuf::new();
    for seg in normalized.split('/') {
        if seg.is_empty() || seg == "." {
            continue;
        }
        if seg == ".." || seg.contains(':') {
            return Err(format!("unsafe relative path in manifest: '{}'", rel));
        }
        out.push(seg);
    }
    if out.as_os_str().is_empty() {
        return Err("empty relative path in manifest".to_string());
    }
    Ok(out)
}

#[cfg(test)]
mod tests {
    use super::*;

    fn make_temp_dir(tag: &str) -> PathBuf {
        let dir = std::env::temp_dir().join(format!(
            "xcpc_cas_test_{}_{}_{}",
            tag,
            std::process::id(),
            crate::ntp_sync::system_unix_ms()
        ));
        let _ = fs::remove_dir_all(&dir);
        fs::create_dir_all(&dir).unwrap();
        dir
    }

    #[test]
    fn test_cas_chunk_verify_delta_and_assemble() {
        let root = make_temp_dir("assemble");
        let cache = CasCache::new(&root).expect("init cas cache");

        let chunk0 = b"Hello XCPC-Hub CAS Chunk 0 -- ";
        let chunk1 = b"Delta Hot Update Payload Chunk 1!";
        let mut full = Vec::new();
        full.extend_from_slice(chunk0);
        full.extend_from_slice(chunk1);

        let sha0 = sha256_hex(chunk0);
        let sha1 = sha256_hex(chunk1);
        let full_sha = sha256_hex(&full);

        // Reject tampered chunk
        assert!(cache.put_chunk(&sha0, b"tampered").is_err());

        // Store chunk0 only first -> diff should report only chunk1 missing!
        cache.put_chunk(&sha0, chunk0).expect("put chunk0");

        let mut manifest = PackageManifest {
            app_id: "exam-client".to_string(),
            version: "2.1.0".to_string(),
            platform: "windows-amd64".to_string(),
            entry_exe: "bin/exam-runner.bat".to_string(),
            total_size: full.len() as u64,
            chunk_size: 30,
            files: vec![FileEntry {
                rel_path: "bin/exam-runner.bat".to_string(),
                size: full.len() as u64,
                sha256: full_sha.clone(),
                chunks: vec![
                    ChunkMeta {
                        index: 0,
                        sha256: sha0.clone(),
                        size: chunk0.len(),
                    },
                    ChunkMeta {
                        index: 1,
                        sha256: sha1.clone(),
                        size: chunk1.len(),
                    },
                ],
            }],
            published_at: "2026-11-30T10:00:00Z".to_string(),
            signature: String::new(),
        };
        manifest.signature = manifest.compute_hmac_signature(b"secret_2026");
        assert!(manifest.verify_hmac_signature(b"secret_2026"));

        let missing = cache.diff_missing_chunks(&manifest);
        assert_eq!(missing.len(), 1);
        assert_eq!(missing[0].sha256, sha1);

        cache.put_chunk(&sha1, chunk1).expect("put chunk1");
        assert!(cache.diff_missing_chunks(&manifest).is_empty());

        let app_dir = cache.app_install_dir("exam-client");
        let entry_path = cache
            .assemble_to_dir(&manifest, &app_dir)
            .expect("assemble app");
        assert!(entry_path.exists());
        let assembled_bytes = fs::read(&entry_path).unwrap();
        assert_eq!(assembled_bytes, full);

        let _ = fs::remove_dir_all(&root);
    }

    #[test]
    fn test_offline_manifest_fallback_on_server_crash() {
        let root = make_temp_dir("offline");
        let cache = CasCache::new(&root).expect("init cas cache");

        let payload = b"@echo off\r\necho OFFLINE_READY\r\n";
        let p_sha = sha256_hex(payload);
        cache.put_chunk(&p_sha, payload).unwrap();

        let mut manifest = PackageManifest {
            app_id: "exam-client".to_string(),
            version: "2.0.0".to_string(),
            platform: "windows-amd64".to_string(),
            entry_exe: "start.bat".to_string(),
            total_size: payload.len() as u64,
            chunk_size: 2097152,
            files: vec![FileEntry {
                rel_path: "start.bat".to_string(),
                size: payload.len() as u64,
                sha256: p_sha.clone(),
                chunks: vec![ChunkMeta {
                    index: 0,
                    sha256: p_sha,
                    size: payload.len(),
                }],
            }],
            published_at: "2026-11-30T09:00:00Z".to_string(),
            signature: String::new(),
        };
        manifest.signature = manifest.compute_hmac_signature(&active_manifest_sign_key());
        cache
            .save_manifest_cache("exam-client", &manifest)
            .expect("persist manifest.cache.json");

        // Point to an unreachable closed local port -> must fall back to verified manifest.cache.json!
        let res = cache
            .resolve_manifest("http://127.0.0.1:9", "exam-client", Duration::from_millis(200))
            .expect("offline fallback must succeed when central server crashes");
        assert!(res.offline_cached);
        assert_eq!(res.manifest.version, "2.0.0");
        assert_eq!(res.manifest.entry_exe, "start.bat");

        let entry = cache
            .assemble_to_dir(&res.manifest, &cache.app_install_dir("exam-client"))
            .expect("assemble from offline cache");
        assert!(entry.exists());
        res.manifest
            .verify_entry_executable(&entry)
            .expect("signed entry_exe must pass integrity check");

        // Tampering the on-disk executable must fail verify_entry_executable
        fs::write(&entry, b"@echo TAMPERED\r\n").unwrap();
        assert!(res.manifest.verify_entry_executable(&entry).is_err());

        // Unsigned or tampered cached manifest must be rejected
        let mut unsigned = manifest.clone();
        unsigned.signature = String::new();
        cache.save_manifest_cache("exam-client", &unsigned).unwrap();
        assert!(cache.load_manifest_cache("exam-client").is_err());

        let _ = fs::remove_dir_all(&root);
    }
}
