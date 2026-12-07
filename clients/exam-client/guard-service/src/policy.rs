use std::collections::HashSet;

#[derive(Clone, Debug, PartialEq, Eq)]
pub enum EnforceMode {
    Mandatory,
    AuditOnly,
    Disabled,
}

impl EnforceMode {
    pub fn from_str(s: &str) -> Self {
        match s.trim().to_ascii_uppercase().as_str() {
            "AUDIT_ONLY" => Self::AuditOnly,
            "DISABLED" => Self::Disabled,
            _ => Self::Mandatory,
        }
    }

    pub fn as_str(&self) -> &'static str {
        match self {
            Self::Mandatory => "MANDATORY",
            Self::AuditOnly => "AUDIT_ONLY",
            Self::Disabled => "DISABLED",
        }
    }
}

#[derive(Clone, Debug)]
pub struct GuardNetworkPolicy {
    pub enforce_mode: EnforceMode,
    pub exam_stage: String,
    pub learning_passthrough: bool,
    pub policy_version: u32,
    pub hub_host: String,
    pub hub_port: u16,
    pub allowed_domains: Vec<String>,
    pub allowed_urls: Vec<String>,
    pub allowed_cidrs: Vec<String>,
}

impl Default for GuardNetworkPolicy {
    fn default() -> Self {
        Self {
            enforce_mode: EnforceMode::Mandatory,
            exam_stage: "PRE_LOCKED".to_string(),
            learning_passthrough: false,
            policy_version: 1,
            hub_host: "127.0.0.1".to_string(),
            hub_port: 8080,
            allowed_domains: vec!["acm.creative3605.com".to_string()],
            allowed_urls: vec!["https://acm.creative3605.com/*".to_string()],
            allowed_cidrs: vec![
                "127.0.0.0/8".to_string(),
                "10.0.0.0/8".to_string(),
                "172.16.0.0/12".to_string(),
                "192.168.0.0/16".to_string(),
            ],
        }
    }
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub enum AccessDecision {
    AllowExempt(&'static str),
    AllowLearning,
    AllowRule(String),
    Block(String),
}

impl AccessDecision {
    pub fn is_allowed(&self) -> bool {
        !matches!(self, AccessDecision::Block(_))
    }
}

impl GuardNetworkPolicy {
    /// Returns true if OS firewall + gateway enforcement should actively block non-allowlisted traffic right now.
    pub fn is_actively_blocking(&self) -> bool {
        if self.learning_passthrough {
            return false;
        }
        if self.enforce_mode != EnforceMode::Mandatory {
            return false;
        }
        !matches!(
            self.exam_stage.as_str(),
            "FREE_MODE" | "SEAT_REGISTRATION" | "ENDED_LOCKED"
        )
    }

    /// Evaluates whether a target host (and optional full HTTP URL) is permitted.
    /// Priority 0: Client infrastructure (loopback, xcpc-hub server) is ALWAYS exempt.
    /// Priority 1: Self-learning mode & SEAT_REGISTRATION always pass through.
    /// Priority 2: Admin domain / wildcard / URL allowlist rules.
    /// Priority 3: Default deny in MANDATORY mode (or allow+audit in AUDIT_ONLY).
    pub fn evaluate(&self, raw_host: &str, raw_url: Option<&str>) -> AccessDecision {
        let host = strip_port(raw_host).to_ascii_lowercase();
        if host.is_empty() {
            return AccessDecision::Block("empty_host".to_string());
        }

        // Priority 0: Permanent client infrastructure exemptions (never blocked)
        if host == "localhost"
            || host == "::1"
            || host.starts_with("127.")
            || (!self.hub_host.is_empty() && host == self.hub_host.to_ascii_lowercase())
        {
            return AccessDecision::AllowExempt("xcpc_infrastructure");
        }

        // Priority 1: Self-learning mode, FREE_MODE, or seat registration mode never interrupts normal traffic
        if self.learning_passthrough
            || self.exam_stage == "FREE_MODE"
            || self.exam_stage == "SEAT_REGISTRATION"
        {
            return AccessDecision::AllowLearning;
        }

        if self.enforce_mode == EnforceMode::Disabled {
            return AccessDecision::AllowExempt("enforcement_disabled");
        }

        // Priority 2A: Exact or wildcard domain allowlist
        for dom in &self.allowed_domains {
            if domain_matches(&host, dom) {
                return AccessDecision::AllowRule(format!("domain:{}", dom));
            }
        }

        // Priority 2B: URL prefix allowlist (full path for HTTP; host match at CONNECT/SNI layer for HTTPS)
        for rule_url in &self.allowed_urls {
            if let Some((rule_scheme, rule_host, rule_path)) = parse_simple_url(rule_url) {
                if !domain_matches(&host, &rule_host) {
                    continue;
                }
                if let Some(actual_url) = raw_url {
                    if let Some((act_scheme, _, act_path)) = parse_simple_url(actual_url) {
                        if act_scheme == "http" && rule_scheme == "http" {
                            if path_matches(&act_path, &rule_path) {
                                return AccessDecision::AllowRule(format!("url:{}", rule_url));
                            }
                            continue;
                        }
                    }
                }
                // For HTTPS CONNECT tunnel (SNI layer), host match permits the TLS tunnel;
                // path-level restriction for HTTPS is enforced in Electron secure_browser.ts!
                return AccessDecision::AllowRule(format!("url_host:{}", rule_host));
            }
        }

        if self.enforce_mode == EnforceMode::AuditOnly {
            return AccessDecision::AllowRule(format!("audit_only:{}", host));
        }

        AccessDecision::Block(format!("blocked_host:{}", host))
    }

    /// Collects all unique hostnames that should be resolved for OS firewall IP allowlisting.
    pub fn effective_hostnames(&self) -> Vec<String> {
        let mut set = HashSet::new();
        if !self.hub_host.is_empty() {
            set.insert(self.hub_host.to_ascii_lowercase());
        }
        for d in &self.allowed_domains {
            let clean = d.trim().trim_start_matches("*.").to_ascii_lowercase();
            if !clean.is_empty() {
                set.insert(clean);
            }
        }
        for u in &self.allowed_urls {
            if let Some((_, h, _)) = parse_simple_url(u) {
                let clean = h.trim_start_matches("*.").to_ascii_lowercase();
                if !clean.is_empty() {
                    set.insert(clean);
                }
            }
        }
        let mut list: Vec<String> = set.into_iter().collect();
        list.sort();
        list
    }
}

pub fn strip_port(host_port: &str) -> &str {
    let s = host_port.trim();
    if s.starts_with('[') {
        if let Some(end) = s.find(']') {
            return &s[1..end];
        }
    }
    if let Some((h, _)) = s.rsplit_once(':') {
        if !h.contains(':') {
            return h;
        }
    }
    s
}

pub fn domain_matches(host: &str, pattern: &str) -> bool {
    let h = host.trim().to_ascii_lowercase();
    let p = pattern.trim().to_ascii_lowercase();
    if p.is_empty() {
        return false;
    }
    if let Some(suffix) = p.strip_prefix("*.") {
        h == suffix || h.ends_with(&format!(".{}", suffix))
    } else {
        h == p
    }
}

pub fn parse_simple_url(raw: &str) -> Option<(String, String, String)> {
    let s = raw.trim();
    let (scheme, rest) = s.split_once("://")?;
    let (host_port, path) = match rest.find('/') {
        Some(idx) => (&rest[..idx], &rest[idx..]),
        None => (rest, "/"),
    };
    let host = strip_port(host_port).to_ascii_lowercase();
    if host.is_empty() {
        return None;
    }
    Some((scheme.to_ascii_lowercase(), host, path.to_string()))
}

fn path_matches(actual_path: &str, rule_path: &str) -> bool {
    let prefix = rule_path.trim_end_matches('*');
    if prefix.is_empty() || prefix == "/" {
        return true;
    }
    actual_path.starts_with(prefix)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_priority_exemptions_and_domain_url_rules() {
        let mut pol = GuardNetworkPolicy::default();
        pol.exam_stage = "RUNNING".to_string();
        pol.hub_host = "192.168.30.5".to_string();
        pol.allowed_domains = vec!["acm.creative3605.com".to_string(), "*.icpc.global".to_string()];
        pol.allowed_urls = vec!["http://10.10.0.8/contest/101/*".to_string()];

        // Priority 0: hub & localhost always allowed
        assert!(pol.evaluate("192.168.30.5:8080", None).is_allowed());
        assert!(pol.evaluate("127.0.0.1:19528", None).is_allowed());

        // Allowed domain & wildcard
        assert!(pol.evaluate("acm.creative3605.com:443", None).is_allowed());
        assert!(pol.evaluate("tools.icpc.global:443", None).is_allowed());

        // HTTP URL path-level allow vs block
        assert!(pol
            .evaluate("10.10.0.8", Some("http://10.10.0.8/contest/101/problems"))
            .is_allowed());
        assert!(!pol
            .evaluate("10.10.0.8", Some("http://10.10.0.8/discuss/secret"))
            .is_allowed());

        // Non-allowlisted AI site blocked
        assert!(!pol.evaluate("chatgpt.com:443", None).is_allowed());

        // Priority 1: Self-learning passthrough allows everything
        pol.learning_passthrough = true;
        assert_eq!(pol.evaluate("cdn.jsdelivr.net:443", None), AccessDecision::AllowLearning);
    }
}
