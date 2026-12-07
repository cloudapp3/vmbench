package netio

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed provinces_cn.json
var embeddedProvincesCNJSON []byte

const (
	// DefaultLargePacketPayloadBytes sizes TCP/ICMP return-delay probes near
	// Ethernet MSS (1460B) while staying safely under 1400B PPPoE/tunnel MTUs.
	DefaultLargePacketPayloadBytes = 1360

	provinceProbeSamples     = 3
	provinceConcurrency      = 32
	provinceTCPDialTimeout   = 1100 * time.Millisecond
	provinceTCPReadTimeout   = 450 * time.Millisecond
	provinceICMPDeadlineSec  = 3
	provinceICMPOverallLimit = 5 * time.Second
)

// ProvinceCarrierOrder defines the canonical Mainland China 3-carrier columns.
func ProvinceCarrierOrder() []string {
	return []string{"ct", "cu", "cm"}
}

// ProvinceCarrierSpec holds TCP endpoints and fallback gateway IPs for one
// province + carrier across IPv4 and IPv6.
type ProvinceCarrierSpec struct {
	TCPv4 []string `json:"tcp_v4,omitempty"`
	IPsv4 []string `json:"ips_v4,omitempty"`
	TCPv6 []string `json:"tcp_v6,omitempty"`
	IPsv6 []string `json:"ips_v6,omitempty"`
}

// ProvinceEntry describes one of the 31 Mainland China provincial regions.
type ProvinceEntry struct {
	Code       string                         `json:"code"`
	NameZH     string                         `json:"name_zh"`
	FullNameZH string                         `json:"full_name_zh"`
	NameEN     string                         `json:"name_en"`
	Carriers   map[string]ProvinceCarrierSpec `json:"carriers"`
}

// ProvinceCatalog is the embedded 31-province x 3-carrier target snapshot.
type ProvinceCatalog struct {
	SchemaVersion int             `json:"schema_version"`
	Revision      string          `json:"revision"`
	Source        string          `json:"source"`
	PayloadBytes  int             `json:"payload_bytes"`
	Provinces     []ProvinceEntry `json:"provinces"`
}

// ProvinceCellResult stores the measured delay evidence for one province x carrier cell.
type ProvinceCellResult struct {
	Carrier         string  `json:"carrier"`
	Status          string  `json:"status"` // ok | error
	Target          string  `json:"target,omitempty"`
	ProbeProtocol   string  `json:"probe_protocol,omitempty"` // tcp-large | tcp-connect | tcp-rst | icmp-large | icmp-echo
	ProbeTool       string  `json:"probe_tool,omitempty"`
	PayloadBytes    int     `json:"payload_bytes,omitempty"`
	ConnectionState string  `json:"connection_state,omitempty"`
	AvgLatencyMs    float64 `json:"avg_latency_ms,omitempty"`
	MinLatencyMs    float64 `json:"min_latency_ms,omitempty"`
	JitterMs        float64 `json:"jitter_ms,omitempty"`
	PacketLoss      float64 `json:"packet_loss"`
	Sent            int     `json:"sent,omitempty"`
	Received        int     `json:"received,omitempty"`
	Message         string  `json:"message,omitempty"`
}

// ProvinceMatrixRow holds CT/CU/CM delay cells for one province.
type ProvinceMatrixRow struct {
	Code   string              `json:"code"`
	NameZH string              `json:"name_zh"`
	NameEN string              `json:"name_en"`
	CT     *ProvinceCellResult `json:"ct,omitempty"`
	CU     *ProvinceCellResult `json:"cu,omitempty"`
	CM     *ProvinceCellResult `json:"cm,omitempty"`
}

// Cell returns the carrier result ("ct", "cu", or "cm") for this province row.
func (r ProvinceMatrixRow) Cell(carrier string) *ProvinceCellResult {
	switch strings.ToLower(strings.TrimSpace(carrier)) {
	case "ct":
		return r.CT
	case "cu":
		return r.CU
	case "cm":
		return r.CM
	default:
		return nil
	}
}

// DominantProtocol summarizes the primary probe protocol used across this row.
func (r ProvinceMatrixRow) DominantProtocol() string {
	counts := make(map[string]int, 3)
	order := []string{}
	for _, c := range []*ProvinceCellResult{r.CT, r.CU, r.CM} {
		if c == nil || c.Status != "ok" || c.ProbeProtocol == "" {
			continue
		}
		label := c.ProbeProtocol
		if c.PayloadBytes > 0 {
			label = fmt.Sprintf("%s/%dB", c.ProbeProtocol, c.PayloadBytes)
		}
		if _, seen := counts[label]; !seen {
			order = append(order, label)
		}
		counts[label]++
	}
	best := "-"
	bestCount := 0
	for _, label := range order {
		if counts[label] > bestCount {
			best = label
			bestCount = counts[label]
		}
	}
	return best
}

// ProvincePingMatrix aggregates the Mainland China 31-province x 3-carrier
// large-packet return delay matrix.
type ProvincePingMatrix struct {
	Revision     string              `json:"revision"`
	IPFamily     string              `json:"ip_family"`
	PayloadBytes int                 `json:"payload_bytes"`
	TotalCells   int                 `json:"total_cells"`
	OKCells      int                 `json:"ok_cells"`
	CarrierAvgMs map[string]float64  `json:"carrier_avg_ms,omitempty"`
	Rows         []ProvinceMatrixRow `json:"rows"`
}

// EmbeddedProvinceCatalog parses and returns the built-in 31-province catalog.
func EmbeddedProvinceCatalog() (ProvinceCatalog, error) {
	var cat ProvinceCatalog
	if err := json.Unmarshal(embeddedProvincesCNJSON, &cat); err != nil {
		return ProvinceCatalog{}, fmt.Errorf("decode embedded provinces_cn.json: %w", err)
	}
	if cat.PayloadBytes <= 0 {
		cat.PayloadBytes = DefaultLargePacketPayloadBytes
	}
	return cat, nil
}

type provinceProbeDeps struct {
	dial      pingDialFunc
	icmpLarge func(ctx context.Context, ip string, family string, payloadBytes int, samples int) icmpEchoEvidence
	samples   int
	workers   int
	dialLimit time.Duration
	readLimit time.Duration
}

func defaultProvinceProbeDeps() provinceProbeDeps {
	dialer := &net.Dialer{Timeout: provinceTCPDialTimeout}
	return provinceProbeDeps{
		dial:      dialer.DialContext,
		icmpLarge: systemICMPLargeProbe,
		samples:   provinceProbeSamples,
		workers:   provinceConcurrency,
		dialLimit: provinceTCPDialTimeout,
		readLimit: provinceTCPReadTimeout,
	}
}

// ProbeProvinceMatrix measures the 31-province x 3-carrier large-packet delay
// matrix for the selected IP family ("v4" or "v6"; "dual" defaults to "v4"
// primary matrix so output stays a clean 31x3 table).
func ProbeProvinceMatrix(ctx context.Context, ipVersion string) (*ProvincePingMatrix, error) {
	cat, err := EmbeddedProvinceCatalog()
	if err != nil {
		return nil, err
	}
	return probeProvinceMatrixWithDeps(ctx, cat, ipVersion, defaultProvinceProbeDeps()), nil
}

func normalizeProvinceFamily(ipVersion string) string {
	switch strings.ToLower(strings.TrimSpace(ipVersion)) {
	case "v6", "ipv6", "6":
		return "v6"
	default:
		return "v4"
	}
}

func probeProvinceMatrixWithDeps(ctx context.Context, cat ProvinceCatalog, ipVersion string, deps provinceProbeDeps) *ProvincePingMatrix {
	family := normalizeProvinceFamily(ipVersion)
	payloadBytes := cat.PayloadBytes
	if payloadBytes <= 0 {
		payloadBytes = DefaultLargePacketPayloadBytes
	}
	if deps.samples <= 0 {
		deps.samples = provinceProbeSamples
	}
	if deps.workers <= 0 {
		deps.workers = provinceConcurrency
	}

	type cellJob struct {
		provIdx int
		carrier string
		spec    ProvinceCarrierSpec
	}

	rows := make([]ProvinceMatrixRow, len(cat.Provinces))
	jobs := make([]cellJob, 0, len(cat.Provinces)*3)
	for i, p := range cat.Provinces {
		rows[i] = ProvinceMatrixRow{
			Code:   p.Code,
			NameZH: p.NameZH,
			NameEN: p.NameEN,
		}
		for _, carrier := range ProvinceCarrierOrder() {
			jobs = append(jobs, cellJob{
				provIdx: i,
				carrier: carrier,
				spec:    p.Carriers[carrier],
			})
		}
	}

	results := make([]*ProvinceCellResult, len(jobs))
	jobCh := make(chan int, len(jobs))
	for idx := range jobs {
		jobCh <- idx
	}
	close(jobCh)

	workers := deps.workers
	if workers > len(jobs) && len(jobs) > 0 {
		workers = len(jobs)
	}
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobCh {
				job := jobs[idx]
				res := probeOneProvinceCell(ctx, job.carrier, job.spec, family, payloadBytes, deps)
				results[idx] = &res
			}
		}()
	}
	wg.Wait()

	okCells := 0
	carrierSums := map[string]float64{}
	carrierCounts := map[string]int{}
	for idx, job := range jobs {
		cell := results[idx]
		switch job.carrier {
		case "ct":
			rows[job.provIdx].CT = cell
		case "cu":
			rows[job.provIdx].CU = cell
		case "cm":
			rows[job.provIdx].CM = cell
		}
		if cell != nil && cell.Status == "ok" {
			okCells++
			carrierSums[job.carrier] += cell.AvgLatencyMs
			carrierCounts[job.carrier]++
		}
	}

	avgs := make(map[string]float64, 3)
	for _, carrier := range ProvinceCarrierOrder() {
		if cnt := carrierCounts[carrier]; cnt > 0 {
			avgs[carrier] = carrierSums[carrier] / float64(cnt)
		}
	}

	return &ProvincePingMatrix{
		Revision:     cat.Revision,
		IPFamily:     family,
		PayloadBytes: payloadBytes,
		TotalCells:   len(jobs),
		OKCells:      okCells,
		CarrierAvgMs: avgs,
		Rows:         rows,
	}
}

func probeOneProvinceCell(ctx context.Context, carrier string, spec ProvinceCarrierSpec, family string, payloadBytes int, deps provinceProbeDeps) ProvinceCellResult {
	if err := ctx.Err(); err != nil {
		return ProvinceCellResult{
			Carrier:    carrier,
			Status:     "error",
			PacketLoss: 100,
			Sent:       deps.samples,
			Message:    err.Error(),
		}
	}

	var tcpCandidates []string
	var ipCandidates []string
	if family == "v6" {
		tcpCandidates = append(tcpCandidates, spec.TCPv6...)
		ipCandidates = append(ipCandidates, spec.IPsv6...)
	} else {
		tcpCandidates = append(tcpCandidates, spec.TCPv4...)
		ipCandidates = append(ipCandidates, spec.IPsv4...)
	}

	var lastErr error
	// 1. Try explicit TCP large-packet endpoints first when configured.
	for _, endpoint := range tcpCandidates {
		if ctx.Err() != nil {
			break
		}
		cell, ok := tryTCPLargeEndpoint(ctx, carrier, endpoint, family, payloadBytes, deps)
		if ok {
			return cell
		}
		if cell.Message != "" {
			lastErr = errors.New(cell.Message)
		}
	}

	// 2. Fallback to Large-Packet ICMP Echo (1360B payload) across gateway IPs.
	// Gateway-only cells (no explicit TCP endpoints) jump straight here instead
	// of burning a dead port-80 TCP timeout first.
	if deps.icmpLarge != nil && ctx.Err() == nil {
		for _, ip := range ipCandidates {
			if ctx.Err() != nil {
				break
			}
			ev := deps.icmpLarge(ctx, ip, family, payloadBytes, deps.samples)
			if len(ev.rtts) > 0 {
				return buildProvinceCellFromRTTs(carrier, ip, "icmp-large", firstNonEmpty(ev.tool, "ping"), payloadBytes, "", ev.rtts, deps.samples)
			}
			if ev.err != nil {
				lastErr = ev.err
			}
		}
		// If 1360B ICMP was dropped by intermediate Path MTU blackhole, retry first IP with standard 56B once.
		if len(ipCandidates) > 0 && ctx.Err() == nil && payloadBytes > 56 {
			ev := deps.icmpLarge(ctx, ipCandidates[0], family, 56, deps.samples)
			if len(ev.rtts) > 0 {
				return buildProvinceCellFromRTTs(carrier, ipCandidates[0], "icmp-echo", firstNonEmpty(ev.tool, "ping"), 56, "", ev.rtts, deps.samples)
			}
			if ev.err != nil {
				lastErr = ev.err
			}
		}
	}

	// 3. If explicit endpoints and ICMP fail, retain the primary gateway's
	// TCP port as a fallback even when other TCP endpoints were configured.
	if len(ipCandidates) > 0 && ctx.Err() == nil {
		ep := net.JoinHostPort(ipCandidates[0], "80")
		if !slices.Contains(tcpCandidates, ep) {
			cell, ok := tryTCPLargeEndpoint(ctx, carrier, ep, family, payloadBytes, deps)
			if ok {
				return cell
			}
			if cell.Message != "" {
				lastErr = errors.New(cell.Message)
			}
		}
	}

	msg := "all candidate endpoints timed out"
	if lastErr != nil {
		msg = lastErr.Error()
	}
	target := ""
	if len(tcpCandidates) > 0 {
		target = tcpCandidates[0]
	} else if len(ipCandidates) > 0 {
		target = ipCandidates[0]
	}
	return ProvinceCellResult{
		Carrier:    carrier,
		Status:     "error",
		Target:     target,
		PacketLoss: 100,
		Sent:       deps.samples,
		Received:   0,
		Message:    msg,
	}
}

func buildLargeTCPProbePayload(endpoint string, payloadBytes int) []byte {
	if payloadBytes < 128 {
		payloadBytes = 128
	}
	host, port, err := net.SplitHostPort(endpoint)
	if err != nil || host == "" {
		host = endpoint
	}
	// On TLS port 443, sending an HTTP plaintext header can leave TLS listeners
	// waiting silently until read timeout; sending a padded TLS record triggers
	// an immediate TLS alert/response in 1 RTT without blocking.
	if port == "443" {
		bodyLen := payloadBytes - 5
		if bodyLen < 32 {
			bodyLen = 32
		}
		buf := make([]byte, 5+bodyLen)
		buf[0] = 0x16 // TLS Handshake record
		buf[1] = 0x03
		buf[2] = 0x01 // TLS 1.0 record layer compatibility
		binary.BigEndian.PutUint16(buf[3:5], uint16(bodyLen))
		buf[5] = 0x01 // ClientHello
		return buf
	}
	prefix := fmt.Sprintf("HEAD / HTTP/1.1\r\nHost: %s\r\nUser-Agent: vmbench-tcp-probe/1.0\r\nConnection: close\r\nX-Pad: ", host)
	suffix := "\r\n\r\n"
	padLen := payloadBytes - len(prefix) - len(suffix)
	if padLen < 1 {
		padLen = 1
	}
	var buf bytes.Buffer
	buf.Grow(len(prefix) + padLen + len(suffix))
	buf.WriteString(prefix)
	buf.Write(bytes.Repeat([]byte{'A'}, padLen))
	buf.WriteString(suffix)
	return buf.Bytes()
}

func tryTCPLargeEndpoint(ctx context.Context, carrier, endpoint, family string, payloadBytes int, deps provinceProbeDeps) (ProvinceCellResult, bool) {
	network := "tcp4"
	if family == "v6" {
		network = "tcp6"
	}
	payload := buildLargeTCPProbePayload(endpoint, payloadBytes)
	largeRTTs := make([]time.Duration, 0, deps.samples)
	connectRTTs := make([]time.Duration, 0, deps.samples)
	rstRTTs := make([]time.Duration, 0, deps.samples)
	var lastErr error

	for i := 0; i < deps.samples; i++ {
		if ctx.Err() != nil {
			lastErr = ctx.Err()
			break
		}
		dialLimit := deps.dialLimit
		if dialLimit <= 0 {
			dialLimit = provinceTCPDialTimeout
		}
		attemptCtx, cancel := context.WithTimeout(ctx, dialLimit)
		start := time.Now()
		conn, err := deps.dial(attemptCtx, network, endpoint)
		dialElapsed := time.Since(start)
		cancel()

		if err != nil {
			if isTCPRST(err) {
				rstRTTs = append(rstRTTs, dialElapsed)
				continue
			}
			lastErr = err
			if i == 0 {
				break
			}
			continue
		}

		if tcpConn, ok := conn.(*net.TCPConn); ok {
			_ = tcpConn.SetNoDelay(true)
		}
		readLimit := deps.readLimit
		if readLimit <= 0 {
			readLimit = provinceTCPReadTimeout
		}
		deadline := time.Now().Add(readLimit)
		if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
			deadline = ctxDeadline
		}
		_ = conn.SetDeadline(deadline)
		_, ackedBefore, hasTCPInfo := kernelTCPInfo(conn)
		writeStart := time.Now()
		written, wErr := conn.Write(payload)
		if wErr != nil || written != len(payload) {
			_ = conn.Close()
			connectRTTs = append(connectRTTs, dialElapsed)
			continue
		}
		rtt, received := waitForLargeTCPResponse(conn, writeStart, deadline, ackedBefore+uint64(written), hasTCPInfo)
		_ = conn.Close()

		if received {
			largeRTTs = append(largeRTTs, rtt)
		} else {
			connectRTTs = append(connectRTTs, dialElapsed)
		}
	}

	if len(largeRTTs) > 0 {
		return buildProvinceCellFromRTTs(carrier, endpoint, "tcp-large", "go-net-dialer", len(payload), PingConnectionStateOpen, largeRTTs, deps.samples), true
	}
	if len(connectRTTs) > 0 {
		state := PingConnectionStateOpen
		if len(rstRTTs) > 0 {
			state = PingConnectionStateMixed
		}
		return buildProvinceCellFromRTTs(carrier, endpoint, "tcp-connect", "go-net-dialer", 0, state, connectRTTs, deps.samples), true
	}
	if len(rstRTTs) > 0 {
		return buildProvinceCellFromRTTs(carrier, endpoint, "tcp-rst", "go-net-dialer", 0, PingConnectionStateRefused, rstRTTs, deps.samples), true
	}
	msg := "tcp probe failed"
	if lastErr != nil {
		msg = lastErr.Error()
	}
	return ProvinceCellResult{Carrier: carrier, Status: "error", Target: endpoint, Message: msg}, false
}

// On Linux, a TCP ACK is sufficient evidence even when the application never
// replies. Poll while reading within the same deadline so silent endpoints
// don't wait out every sample once the full payload has been acknowledged.
func waitForLargeTCPResponse(conn net.Conn, start, deadline time.Time, wantAcked uint64, hasTCPInfo bool) (time.Duration, bool) {
	var oneByte [1]byte
	for {
		if hasTCPInfo {
			if rtt, acked, ok := kernelTCPInfo(conn); ok && acked >= wantAcked {
				return rtt, true
			}
			if !time.Now().Before(deadline) {
				return 0, false
			}
			readDeadline := time.Now().Add(50 * time.Millisecond)
			if deadline.Before(readDeadline) {
				readDeadline = deadline
			}
			_ = conn.SetReadDeadline(readDeadline)
		}
		n, err := conn.Read(oneByte[:])
		if !hasTCPInfo {
			return time.Since(start), n > 0
		}
		if err != nil {
			if e, ok := err.(net.Error); !ok || !e.Timeout() {
				rtt, acked, ok := kernelTCPInfo(conn)
				return rtt, ok && acked >= wantAcked
			}
		}
	}
}

func buildProvinceCellFromRTTs(carrier, target, proto, tool string, payloadBytes int, connState string, rtts []time.Duration, sent int) ProvinceCellResult {
	if sent < len(rtts) {
		sent = len(rtts)
	}
	minRTT := rtts[0]
	for _, d := range rtts[1:] {
		if d < minRTT {
			minRTT = d
		}
	}
	loss := float64(sent-len(rtts)) / float64(sent) * 100
	if loss < 0 {
		loss = 0
	}
	return ProvinceCellResult{
		Carrier:         carrier,
		Status:          "ok",
		Target:          target,
		ProbeProtocol:   proto,
		ProbeTool:       tool,
		PayloadBytes:    payloadBytes,
		ConnectionState: connState,
		AvgLatencyMs:    avgDuration(rtts).Seconds() * 1000,
		MinLatencyMs:    minRTT.Seconds() * 1000,
		JitterMs:        jitterDuration(rtts).Seconds() * 1000,
		PacketLoss:      loss,
		Sent:            sent,
		Received:        len(rtts),
	}
}

func systemICMPLargeProbe(ctx context.Context, ip string, family string, payloadBytes int, samples int) icmpEchoEvidence {
	if strings.TrimSpace(ip) == "" {
		return icmpEchoEvidence{err: errors.New("empty target IP")}
	}
	if samples <= 0 {
		samples = provinceProbeSamples
	}
	if payloadBytes <= 0 {
		payloadBytes = DefaultLargePacketPayloadBytes
	}
	spec := icmpLargeCommandSpecFor(ip, family, payloadBytes, samples, true)
	path, err := exec.LookPath(spec.name)
	if err != nil {
		return icmpEchoEvidence{err: fmt.Errorf("ping binary %s unavailable: %w", spec.name, err)}
	}
	runCtx, cancel := context.WithTimeout(ctx, provinceICMPOverallLimit)
	defer cancel()
	output, runErr := runTraceCommand(runCtx, path, spec.args...)
	rtts := parseICMPEchoTimes(output)
	if len(rtts) == 0 && runErr != nil && runtime.GOOS != "windows" && looksLikeRejectedIntervalFlag(output) {
		compat := icmpLargeCommandSpecFor(ip, family, payloadBytes, samples, false)
		output, runErr = runTraceCommand(runCtx, path, compat.args...)
		rtts = parseICMPEchoTimes(output)
	}
	if len(rtts) == 0 {
		if runErr != nil {
			return icmpEchoEvidence{err: fmt.Errorf("ping %s: %v", spec.name, runErr)}
		}
		return icmpEchoEvidence{err: errors.New("no icmp echo replies")}
	}
	return icmpEchoEvidence{rtts: rtts, tool: spec.name}
}

func icmpLargeCommandSpecFor(ip, family string, payloadBytes, count int, fastInterval bool) icmpCommandSpec {
	cnt := strconv.Itoa(count)
	size := strconv.Itoa(payloadBytes)
	isV6 := family == "v6" || strings.Contains(ip, ":")
	if runtime.GOOS == "windows" {
		return icmpCommandSpec{name: "ping", args: []string{"-n", cnt, "-l", size, "-w", "1000", ip}}
	}
	if runtime.GOOS == "darwin" {
		name := "ping"
		if isV6 {
			name = "ping6"
		}
		args := []string{"-c", cnt}
		if fastInterval {
			args = append(args, "-i", icmpEchoFastInterval)
		}
		args = append(args, "-s", size, "-t", strconv.Itoa(provinceICMPDeadlineSec), ip)
		return icmpCommandSpec{name: name, args: args}
	}
	args := []string{"-c", cnt}
	if fastInterval {
		args = append(args, "-i", icmpEchoFastInterval)
	}
	args = append(args, "-s", size, "-w", strconv.Itoa(provinceICMPDeadlineSec))
	if isV6 {
		args = append(args, "-6")
	}
	args = append(args, ip)
	return icmpCommandSpec{name: "ping", args: args}
}
