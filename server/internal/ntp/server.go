package ntp

import (
	"encoding/binary"
	"math"
	"net"
	"sync"
	"time"
)

const ntpEpochOffset = 2208988800

type Status struct {
	SyncedServer   string    `json:"synced_server"`
	OffsetMs       float64   `json:"offset_ms"`
	Stratum        uint8     `json:"stratum"`
	LastSyncAt     time.Time `json:"last_sync_at"`
	ListenUDPAddr  string    `json:"listen_udp_addr"`
	UpstreamOnline bool      `json:"upstream_online"`
}

// Service implements a two-tier NTPv4/SNTP server:
// Tier 1: Periodically queries public authoritative NTP servers (fallback to local clock if offline).
// Tier 2: Serves standard UDP NTPv4 packets + HTTP time metadata to all contest clients.
type Service struct {
	mu             sync.RWMutex
	upstreams      []string
	listenAddr     string
	syncInterval   time.Duration
	offset         time.Duration
	syncedServer   string
	lastSync       time.Time
	upstreamOnline bool
	conn           *net.UDPConn
	stopCh         chan struct{}
}

func NewService(listenAddr string, upstreams []string, syncIntervalSec int) *Service {
	if syncIntervalSec <= 0 {
		syncIntervalSec = 120
	}
	return &Service{
		upstreams:    upstreams,
		listenAddr:   listenAddr,
		syncInterval: time.Duration(syncIntervalSec) * time.Second,
		stopCh:       make(chan struct{}),
	}
}

func (s *Service) Now() time.Time {
	s.mu.RLock()
	off := s.offset
	s.mu.RUnlock()
	return time.Now().Add(off)
}

func (s *Service) Status() Status {
	s.mu.RLock()
	defer s.mu.RUnlock()
	stratum := uint8(3)
	if !s.upstreamOnline {
		stratum = 8 // local fallback stratum when isolated in LAN
	}
	return Status{
		SyncedServer:   s.syncedServer,
		OffsetMs:       math.Round(float64(s.offset.Microseconds())/10.0) / 100.0,
		Stratum:        stratum,
		LastSyncAt:     s.lastSync,
		ListenUDPAddr:  s.listenAddr,
		UpstreamOnline: s.upstreamOnline,
	}
}

func (s *Service) Start() error {
	go s.syncLoop()

	if s.listenAddr == "" || s.listenAddr == "disabled" {
		return nil
	}
	udpAddr, err := net.ResolveUDPAddr("udp", s.listenAddr)
	if err != nil {
		return err
	}
	conn, err := net.ListenUDP("udp", udpAddr)
	if err != nil {
		// Non-fatal if port is occupied; HTTP millisecond time sync still operates
		return err
	}
	s.mu.Lock()
	s.conn = conn
	s.listenAddr = conn.LocalAddr().String()
	s.mu.Unlock()

	go s.serveUDP(conn)
	return nil
}

func (s *Service) Stop() {
	close(s.stopCh)
	s.mu.Lock()
	if s.conn != nil {
		_ = s.conn.Close()
	}
	s.mu.Unlock()
}

func (s *Service) syncLoop() {
	s.SyncOnce()
	ticker := time.NewTicker(s.syncInterval)
	defer ticker.Stop()
	for {
		select {
		case <-s.stopCh:
			return
		case <-ticker.C:
			s.SyncOnce()
		}
	}
}

func (s *Service) SyncOnce() {
	for _, host := range s.upstreams {
		off, err := queryUpstreamNTP(host, 2*time.Second)
		if err == nil {
			s.mu.Lock()
			s.offset = off
			s.syncedServer = host
			s.lastSync = time.Now()
			s.upstreamOnline = true
			s.mu.Unlock()
			return
		}
	}
	s.mu.Lock()
	if s.lastSync.IsZero() {
		s.syncedServer = "local-monotonic-clock"
		s.lastSync = time.Now()
	}
	s.upstreamOnline = false
	s.mu.Unlock()
}

func (s *Service) serveUDP(conn *net.UDPConn) {
	buf := make([]byte, 48)
	for {
		n, remoteAddr, err := conn.ReadFromUDP(buf)
		if err != nil {
			select {
			case <-s.stopCh:
				return
			default:
				continue
			}
		}
		if n < 48 {
			continue
		}
		rxTime := s.Now()
		resp := buildNTPResponse(buf[:48], rxTime, s.Now(), s.Status().Stratum)
		_, _ = conn.WriteToUDP(resp, remoteAddr)
	}
}

func queryUpstreamNTP(addr string, timeout time.Duration) (time.Duration, error) {
	conn, err := net.DialTimeout("udp", addr, timeout)
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))

	req := make([]byte, 48)
	req[0] = 0x23 // LI=0, VN=4, Mode=3 (Client)
	t1 := time.Now()
	sec, frac := toNTPTime(t1)
	binary.BigEndian.PutUint32(req[40:44], sec)
	binary.BigEndian.PutUint32(req[44:48], frac)

	if _, err := conn.Write(req); err != nil {
		return 0, err
	}
	resp := make([]byte, 48)
	if _, err := conn.Read(resp); err != nil {
		return 0, err
	}
	t4 := time.Now()
	t2 := fromNTPTime(binary.BigEndian.Uint32(resp[32:36]), binary.BigEndian.Uint32(resp[36:40]))
	t3 := fromNTPTime(binary.BigEndian.Uint32(resp[40:44]), binary.BigEndian.Uint32(resp[44:48]))

	// Standard NTP clock offset: ((t2 - t1) + (t3 - t4)) / 2
	offset := (t2.Sub(t1) + t3.Sub(t4)) / 2
	return offset, nil
}

func buildNTPResponse(req []byte, rxTime, txTime time.Time, stratum uint8) []byte {
	resp := make([]byte, 48)
	vn := (req[0] >> 3) & 0x07
	if vn == 0 {
		vn = 4
	}
	resp[0] = (0 << 6) | (vn << 3) | 4 // LI=0, VN=client_vn, Mode=4 (Server)
	resp[1] = stratum
	resp[2] = 6    // Poll
	resp[3] = 0xEC // Precision (~ -20)
	copy(resp[12:16], []byte("XCPC"))

	// Reference timestamp
	refSec, refFrac := toNTPTime(rxTime)
	binary.BigEndian.PutUint32(resp[16:20], refSec)
	binary.BigEndian.PutUint32(resp[20:24], refFrac)

	// Originate timestamp = client's transmit timestamp
	copy(resp[24:32], req[40:48])

	// Receive timestamp
	rxSec, rxFrac := toNTPTime(rxTime)
	binary.BigEndian.PutUint32(resp[32:36], rxSec)
	binary.BigEndian.PutUint32(resp[36:40], rxFrac)

	// Transmit timestamp
	txSec, txFrac := toNTPTime(txTime)
	binary.BigEndian.PutUint32(resp[40:44], txSec)
	binary.BigEndian.PutUint32(resp[44:48], txFrac)

	return resp
}

func toNTPTime(t time.Time) (uint32, uint32) {
	u := t.UTC()
	secs := uint32(u.Unix() + ntpEpochOffset)
	frac := uint32((uint64(u.Nanosecond()) << 32) / 1_000_000_000)
	return secs, frac
}

func fromNTPTime(sec, frac uint32) time.Time {
	unixSec := int64(sec) - ntpEpochOffset
	nanos := (int64(frac) * 1_000_000_000) >> 32
	return time.Unix(unixSec, nanos)
}
