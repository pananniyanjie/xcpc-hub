package proctor

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"xcpc-hub/server/internal/control"
)

// NetworkPolicy controls mandatory OS firewall (UFW / WFP) and local SNI/HTTP proxy gateway allowlists.
type NetworkPolicy struct {
	ContestID      string   `json:"contest_id"`
	RoomID         string   `json:"room_id"`
	EnforceMode    string   `json:"enforce_mode"` // MANDATORY | AUDIT_ONLY | DISABLED
	AllowedDomains []string `json:"allowed_domains"`
	AllowedURLs    []string `json:"allowed_urls"`
	AllowedCIDRs   []string `json:"allowed_cidrs"`
	PolicyVersion  int      `json:"policy_version"`
	UpdatedAt      string   `json:"updated_at"`
}

// OfflineEventItem represents a cached client-side proctoring or firewall event flushed upon reconnect.
type OfflineEventItem struct {
	EventKey          string                 `json:"event_key"`
	AlertType         string                 `json:"alert_type"`
	ObservedAt        string                 `json:"observed_at"`
	ObservedTeamID    string                 `json:"observed_team_id"`
	ObservedSeatID    string                 `json:"observed_seat_id"`
	ObservedContestID string                 `json:"observed_contest_id"`
	Severity          string                 `json:"severity"`
	Title             string                 `json:"title"`
	Detail            map[string]interface{} `json:"detail"`
	VideoOffsetSec    int                    `json:"video_offset_sec"`
}

func defaultNetworkPolicy(contestID, roomID string) NetworkPolicy {
	return NetworkPolicy{
		ContestID:      contestID,
		RoomID:         roomID,
		EnforceMode:    "MANDATORY",
		AllowedDomains: []string{"acm.creative3605.com"},
		AllowedURLs:    []string{"https://acm.creative3605.com/*"},
		AllowedCIDRs:   []string{"127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"},
		PolicyVersion:  1,
		UpdatedAt:      time.Now().Format(time.RFC3339),
	}
}

func normalizeStringSlice(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		trimmed := strings.TrimSpace(s)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		out = append(out, trimmed)
	}
	return out
}

// GetNetworkPolicy loads the effective network allowlist policy for a contest (room-specific falling back to global).
func (s *Service) GetNetworkPolicy(contestID, roomID string) NetworkPolicy {
	var enforceMode, domainsRaw, urlsRaw, cidrsRaw, updatedAt string
	var ver int

	// Try room-specific first, then contest-global
	err := s.Store.DB.QueryRow(`
		SELECT COALESCE(network_enforce_mode, 'MANDATORY'),
		       COALESCE(allowed_domains, '[]'),
		       COALESCE(allowed_urls, '[]'),
		       COALESCE(allowed_cidrs, '[]'),
		       COALESCE(policy_version, 1),
		       COALESCE(updated_at, '')
		FROM policy_profiles
		WHERE contest_id = ? AND (room_id = '' OR (room_id = ? AND COALESCE(network_saved, 0) = 1))
		ORDER BY CASE WHEN room_id = ? AND ? != '' THEN 0 ELSE 1 END, policy_version DESC
		LIMIT 1
	`, contestID, roomID, roomID, roomID).Scan(&enforceMode, &domainsRaw, &urlsRaw, &cidrsRaw, &ver, &updatedAt)
	if err != nil {
		return defaultNetworkPolicy(contestID, roomID)
	}

	p := NetworkPolicy{
		ContestID:     contestID,
		RoomID:        roomID,
		EnforceMode:   enforceMode,
		PolicyVersion: ver,
		UpdatedAt:     updatedAt,
	}
	_ = json.Unmarshal([]byte(domainsRaw), &p.AllowedDomains)
	_ = json.Unmarshal([]byte(urlsRaw), &p.AllowedURLs)
	_ = json.Unmarshal([]byte(cidrsRaw), &p.AllowedCIDRs)
	if p.AllowedDomains == nil {
		p.AllowedDomains = []string{}
	}
	if p.AllowedURLs == nil {
		p.AllowedURLs = []string{}
	}
	if p.AllowedCIDRs == nil {
		p.AllowedCIDRs = []string{}
	}
	if p.PolicyVersion <= 0 {
		p.PolicyVersion = 1
	}
	return p
}

// SaveAndBroadcastNetworkPolicy persists the updated website/CIDR allowlist, increments policy_version,
// and immediately pushes `UPDATE_NETWORK_POLICY` to all matching exam clients via `/api/v1/control/ws`.
func (s *Service) SaveAndBroadcastNetworkPolicy(contestID, roomID string, req NetworkPolicy, issuedBy string) (NetworkPolicy, int, error) {
	mode := strings.ToUpper(strings.TrimSpace(req.EnforceMode))
	if mode == "" {
		mode = "MANDATORY"
	}
	if mode != "MANDATORY" && mode != "AUDIT_ONLY" && mode != "DISABLED" {
		return NetworkPolicy{}, 0, errors.New("enforce_mode must be MANDATORY, AUDIT_ONLY, or DISABLED")
	}

	domains := normalizeStringSlice(req.AllowedDomains)
	urls := normalizeStringSlice(req.AllowedURLs)
	cidrs := normalizeStringSlice(req.AllowedCIDRs)
	if len(cidrs) == 0 {
		cidrs = []string{"127.0.0.0/8"}
	}

	profileID := "prof_" + contestID + "_" + roomID
	var curVer int
	err := s.Store.DB.QueryRow(`SELECT COALESCE(policy_version, 0) FROM policy_profiles WHERE id = ?`, profileID).Scan(&curVer)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return NetworkPolicy{}, 0, err
	}
	nextVer := curVer + 1
	now := time.Now().Format(time.RFC3339)

	domJSON, _ := json.Marshal(domains)
	urlJSON, _ := json.Marshal(urls)
	cidrJSON, _ := json.Marshal(cidrs)

	_, err = s.Store.DB.Exec(`
		INSERT INTO policy_profiles (id, contest_id, room_id, name, allowed_cidrs, allowed_urls, network_enforce_mode, allowed_domains, policy_version, updated_at, network_saved)
		VALUES (?, ?, ?, '考场网络白名单策略', ?, ?, ?, ?, ?, ?, 1)
		ON CONFLICT(id) DO UPDATE SET
			network_saved = 1,
			allowed_cidrs = excluded.allowed_cidrs,
			allowed_urls = excluded.allowed_urls,
			network_enforce_mode = excluded.network_enforce_mode,
			allowed_domains = excluded.allowed_domains,
			policy_version = excluded.policy_version,
			updated_at = excluded.updated_at
	`, profileID, contestID, roomID, string(cidrJSON), string(urlJSON), mode, string(domJSON), nextVer, now)
	if err != nil {
		return NetworkPolicy{}, 0, err
	}

	saved := NetworkPolicy{
		ContestID:      contestID,
		RoomID:         roomID,
		EnforceMode:    mode,
		AllowedDomains: domains,
		AllowedURLs:    urls,
		AllowedCIDRs:   cidrs,
		PolicyVersion:  nextVer,
		UpdatedAt:      now,
	}

	delivered := 0
	if s.CtrlHub != nil {
		scope := control.Scope{Type: "CONTEST", Target: contestID}
		if roomID != "" {
			scope = control.Scope{Type: "ROOM", Target: roomID}
		}
		_, delivered = s.CtrlHub.DispatchCommand(contestID, scope, "UPDATE_NETWORK_POLICY", saved, issuedBy)
	}
	return saved, delivered, nil
}

// IngestOfflineAlertBatch ingests cached offline proctoring/firewall events flushed by an exam client after reconnect.
func (s *Service) IngestOfflineAlertBatch(contestID, clientID, roomID, seatCode, teamID string, items []OfflineEventItem) (int, error) {
	accepted := 0
	for _, it := range items {
		atype := strings.TrimSpace(it.AlertType)
		if atype == "" {
			atype = "OFFLINE_EVENT"
		}
		sev := strings.ToUpper(strings.TrimSpace(it.Severity))
		if sev == "" {
			sev = "HIGH"
		}
		title := strings.TrimSpace(it.Title)
		if title == "" {
			title = atype
		}
		if it.Detail == nil {
			it.Detail = map[string]interface{}{}
		}
		if it.EventKey != "" {
			it.Detail["event_key"] = it.EventKey
		}
		it.Detail["offline_replayed"] = true
		if _, tracked := examActivityKinds[atype]; tracked {
			if isCookieActivity(atype) {
				observedAt, _ := time.Parse(time.RFC3339Nano, it.ObservedAt)
				observation := cookieObservation{
					contestID: it.ObservedContestID,
					teamID:    it.ObservedTeamID,
					seatID:    it.ObservedSeatID,
					eventKey:  it.EventKey,
				}
				created, err := s.recordExamActivity(contestID, clientID, atype, observedAt, &observation, it.Detail, it.VideoOffsetSec)
				if err != nil {
					return accepted, err
				}
				if created {
					accepted++
				}
			}
			continue
		}
		_, created := s.RecordAlert(contestID, roomID, seatCode, teamID, clientID, sev, atype, title, it.Detail, "", it.VideoOffsetSec)
		if created {
			accepted++
		}
	}
	return accepted, nil
}
