//! Lightweight pure-std HTTP/1.1 client for XCPC-Hub Launcher (NTP fallback, CAS manifest, P2P chunks & tracker).

use std::collections::HashMap;
use std::io::{Read, Write};
use std::net::{SocketAddr, TcpStream, ToSocketAddrs};
use std::time::Duration;

#[derive(Debug, Clone)]
pub struct ParsedUrl {
    pub host: String,
    pub port: u16,
    pub path_and_query: String,
}

impl ParsedUrl {
    pub fn parse(raw: &str) -> Result<Self, String> {
        let trimmed = raw.trim();
        let rest = if let Some(r) = trimmed.strip_prefix("http://") {
            r
        } else if trimmed.starts_with("https://") {
            return Err("pure-std HTTP client expects http:// LAN/Hub URL".to_string());
        } else {
            trimmed
        };

        let (authority, path_and_query) = match rest.find('/') {
            Some(idx) => (&rest[..idx], rest[idx..].to_string()),
            None => (rest, "/".to_string()),
        };

        if authority.is_empty() {
            return Err(format!("empty host in URL '{}'", raw));
        }

        let (host, port) = if authority.starts_with('[') {
            // IPv6 [::1]:8080
            let end = authority
                .find(']')
                .ok_or_else(|| "unclosed IPv6 bracket".to_string())?;
            let h = authority[1..end].to_string();
            let p = if authority.len() > end + 1 && authority.as_bytes()[end + 1] == b':' {
                authority[end + 2..]
                    .parse::<u16>()
                    .map_err(|_| "invalid port".to_string())?
            } else {
                80
            };
            (h, p)
        } else if let Some(colon) = authority.rfind(':') {
            let h = authority[..colon].to_string();
            let p = authority[colon + 1..]
                .parse::<u16>()
                .map_err(|_| format!("invalid port in '{}'", authority))?;
            (h, p)
        } else {
            (authority.to_string(), 80)
        };

        Ok(Self {
            host,
            port,
            path_and_query,
        })
    }

    pub fn base_url(&self) -> String {
        format!("http://{}:{}", self.host, self.port)
    }
}

#[derive(Debug, Clone)]
pub struct HttpResponse {
    pub status: u16,
    pub headers: HashMap<String, String>, // lowercased header names
    pub body: Vec<u8>,
}

impl HttpResponse {
    pub fn header(&self, name: &str) -> Option<&str> {
        self.headers.get(&name.to_ascii_lowercase()).map(|s| s.as_str())
    }

    pub fn text(&self) -> Result<String, String> {
        String::from_utf8(self.body.clone()).map_err(|e| format!("invalid utf8 body: {}", e))
    }
}

pub fn http_get(url: &str, timeout: Duration) -> Result<HttpResponse, String> {
    http_request("GET", url, None, timeout)
}

pub fn http_post_json(url: &str, json_body: &str, timeout: Duration) -> Result<HttpResponse, String> {
    http_request(
        "POST",
        url,
        Some(("application/json", json_body.as_bytes())),
        timeout,
    )
}

pub fn http_request(
    method: &str,
    url: &str,
    body_opt: Option<(&str, &[u8])>,
    timeout: Duration,
) -> Result<HttpResponse, String> {
    let parsed = ParsedUrl::parse(url)?;
    let addr_str = format!("{}:{}", parsed.host, parsed.port);
    let addrs: Vec<SocketAddr> = addr_str
        .to_socket_addrs()
        .map_err(|e| format!("DNS/resolve failed for {}: {}", addr_str, e))?
        .collect();
    let sock_addr = addrs
        .first()
        .copied()
        .ok_or_else(|| format!("no socket address resolved for {}", addr_str))?;

    let mut stream = TcpStream::connect_timeout(&sock_addr, timeout)
        .map_err(|e| format!("connect timeout/error to {}: {}", addr_str, e))?;
    let _ = stream.set_read_timeout(Some(timeout));
    let _ = stream.set_write_timeout(Some(timeout));

    let mut req_head = format!(
        "{} {} HTTP/1.1\r\nHost: {}:{}\r\nUser-Agent: xcpc-launcher/2.0\r\nConnection: close\r\n",
        method, parsed.path_and_query, parsed.host, parsed.port
    );
    if let Some((content_type, body)) = body_opt {
        req_head.push_str(&format!(
            "Content-Type: {}\r\nContent-Length: {}\r\n",
            content_type,
            body.len()
        ));
    }
    req_head.push_str("\r\n");

    stream
        .write_all(req_head.as_bytes())
        .map_err(|e| format!("write headers failed: {}", e))?;
    if let Some((_, body)) = body_opt {
        stream
            .write_all(body)
            .map_err(|e| format!("write body failed: {}", e))?;
    }
    let _ = stream.flush();

    let mut raw = Vec::new();
    stream
        .read_to_end(&mut raw)
        .map_err(|e| format!("read response failed: {}", e))?;

    parse_http_response(&raw)
}

fn parse_http_response(raw: &[u8]) -> Result<HttpResponse, String> {
    let sep_pos = raw
        .windows(4)
        .position(|w| w == b"\r\n\r\n")
        .ok_or_else(|| "malformed HTTP response: missing header terminator".to_string())?;

    let header_str = std::str::from_utf8(&raw[..sep_pos])
        .map_err(|_| "invalid utf-8 in HTTP headers".to_string())?;
    let mut lines = header_str.split("\r\n");
    let status_line = lines
        .next()
        .ok_or_else(|| "missing HTTP status line".to_string())?;
    let mut parts = status_line.split_whitespace();
    let _http_ver = parts.next().ok_or_else(|| "missing HTTP version".to_string())?;
    let status: u16 = parts
        .next()
        .ok_or_else(|| "missing HTTP status code".to_string())?
        .parse()
        .map_err(|_| format!("invalid HTTP status line '{}'", status_line))?;

    let mut headers = HashMap::new();
    for line in lines {
        if let Some((k, v)) = line.split_once(':') {
            headers.insert(k.trim().to_ascii_lowercase(), v.trim().to_string());
        }
    }

    let body_slice = &raw[sep_pos + 4..];
    let body = if headers
        .get("transfer-encoding")
        .map(|v| v.to_ascii_lowercase().contains("chunked"))
        .unwrap_or(false)
    {
        decode_chunked(body_slice)?
    } else if let Some(cl_str) = headers.get("content-length") {
        if let Ok(cl) = cl_str.parse::<usize>() {
            body_slice[..cl.min(body_slice.len())].to_vec()
        } else {
            body_slice.to_vec()
        }
    } else {
        body_slice.to_vec()
    };

    Ok(HttpResponse {
        status,
        headers,
        body,
    })
}

fn decode_chunked(mut src: &[u8]) -> Result<Vec<u8>, String> {
    let mut out = Vec::new();
    loop {
        let crlf = src
            .windows(2)
            .position(|w| w == b"\r\n")
            .ok_or_else(|| "invalid chunked encoding: missing chunk size CRLF".to_string())?;
        let size_line = std::str::from_utf8(&src[..crlf])
            .map_err(|_| "invalid utf-8 chunk size".to_string())?;
        let hex_part = size_line.split(';').next().unwrap_or("").trim();
        let chunk_len = usize::from_str_radix(hex_part, 16)
            .map_err(|_| format!("invalid chunk size '{}'", hex_part))?;
        src = &src[crlf + 2..];
        if chunk_len == 0 {
            break;
        }
        if src.len() < chunk_len + 2 {
            return Err("truncated chunked body".to_string());
        }
        out.extend_from_slice(&src[..chunk_len]);
        src = &src[chunk_len + 2..];
    }
    Ok(out)
}

pub fn url_encode_component(s: &str) -> String {
    let mut out = String::with_capacity(s.len());
    for b in s.bytes() {
        if b.is_ascii_alphanumeric() || matches!(b, b'-' | b'_' | b'.' | b'~') {
            out.push(b as char);
        } else {
            out.push_str(&format!("%{:02X}", b));
        }
    }
    out
}
