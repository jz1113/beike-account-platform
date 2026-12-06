package store

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"meituan-novel-backend/internal/model"
)

// ==================== 超级管理员：宝塔面板级服务器与平台实时监控 ====================

const maxMonitorHistory = 36

type systemMonitor struct {
	mu           sync.RWMutex
	osPretty     string
	history      []model.SystemMetricPoint
	lastSampleAt time.Time
	lastRxBytes  uint64
	lastTxBytes  uint64
	lastCPUTotal uint64
	lastCPUIdle  uint64
	lastSnap     hostTelemetrySnap
	stopCh       chan struct{}
	stopOnce     sync.Once
}

type hostTelemetrySnap struct {
	cpuPct     float64
	memTotalMB int64
	memUsedMB  int64
	memPct     float64
	load1      float64
	load5      float64
	load15     float64
	loadPct    float64
	netRxKBps  float64
	netTxKBps  float64
	netTotalRx float64
	netTotalTx float64
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func readOSPretty() string {
	ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
	defer cancel()

	if runtime.GOOS == "darwin" {
		if out, err := exec.CommandContext(ctx, "sw_vers", "-productVersion").Output(); err == nil {
			ver := strings.TrimSpace(string(out))
			if ver != "" {
				return fmt.Sprintf("macOS %s (%s)", ver, runtime.GOARCH)
			}
		}
		return fmt.Sprintf("macOS (%s)", runtime.GOARCH)
	}

	if data, err := os.ReadFile("/etc/os-release"); err == nil {
		for _, ln := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(ln, "PRETTY_NAME=") {
				val := strings.TrimPrefix(ln, "PRETTY_NAME=")
				val = strings.Trim(val, `"`)
				if val != "" {
					return fmt.Sprintf("%s (%s)", val, runtime.GOARCH)
				}
			}
		}
	}
	return fmt.Sprintf("%s (%s)", runtime.GOOS, runtime.GOARCH)
}

func readLoadAvg(cores int) (load1, load5, load15, loadPct float64) {
	if cores <= 0 {
		cores = 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
	defer cancel()

	if runtime.GOOS == "darwin" {
		if out, err := exec.CommandContext(ctx, "sysctl", "-n", "vm.loadavg").Output(); err == nil {
			cleaned := strings.NewReplacer("{", "", "}", "").Replace(string(out))
			fields := strings.Fields(cleaned)
			if len(fields) >= 3 {
				load1, _ = strconv.ParseFloat(fields[0], 64)
				load5, _ = strconv.ParseFloat(fields[1], 64)
				load15, _ = strconv.ParseFloat(fields[2], 64)
			}
		}
	} else if data, err := os.ReadFile("/proc/loadavg"); err == nil {
		fields := strings.Fields(string(data))
		if len(fields) >= 3 {
			load1, _ = strconv.ParseFloat(fields[0], 64)
			load5, _ = strconv.ParseFloat(fields[1], 64)
			load15, _ = strconv.ParseFloat(fields[2], 64)
		}
	}

	pct := (load1 / float64(cores)) * 100.0
	if pct < 0 {
		pct = 0
	} else if pct > 100 {
		pct = 100
	}
	return round2(load1), round2(load5), round2(load15), round1(pct)
}

func readLinuxCPUTimes() (total, idle uint64, ok bool) {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, 0, false
	}
	for _, ln := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(ln, "cpu ") {
			fields := strings.Fields(ln)
			if len(fields) < 5 {
				return 0, 0, false
			}
			for idx, raw := range fields[1:] {
				v, err := strconv.ParseUint(raw, 10, 64)
				if err != nil {
					continue
				}
				total += v
				if idx == 3 || idx == 4 {
					idle += v
				}
			}
			return total, idle, total > 0
		}
	}
	return 0, 0, false
}

func readDarwinCPUUsedPct(cores int) float64 {
	if cores <= 0 {
		cores = 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
	defer cancel()

	out, err := exec.CommandContext(ctx, "ps", "-A", "-o", "%cpu").Output()
	if err != nil {
		return 0
	}
	var sum float64
	for i, ln := range strings.Split(string(out), "\n") {
		if i == 0 {
			continue
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(ln), 64)
		if err == nil && v >= 0 {
			sum += v
		}
	}
	pct := sum / float64(cores)
	if pct < 0.5 && sum > 0 {
		pct = 0.5
	} else if pct > 100 {
		pct = 100
	}
	return round1(pct)
}

func readNetBytes() (rxBytes, txBytes uint64) {
	ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
	defer cancel()

	if runtime.GOOS == "darwin" {
		out, err := exec.CommandContext(ctx, "netstat", "-ibn").Output()
		if err != nil {
			return 0, 0
		}
		var enRx, enTx, allRx, allTx uint64
		seenIface := map[string]bool{}
		for _, ln := range strings.Split(string(out), "\n") {
			if !strings.Contains(ln, "<Link#") {
				continue
			}
			fields := strings.Fields(ln)
			if len(fields) < 10 {
				continue
			}
			iface := strings.TrimSuffix(fields[0], "*")
			if strings.HasPrefix(iface, "lo") || seenIface[iface] {
				continue
			}
			seenIface[iface] = true
			ib, err1 := strconv.ParseUint(fields[len(fields)-5], 10, 64)
			ob, err2 := strconv.ParseUint(fields[len(fields)-2], 10, 64)
			if err1 != nil || err2 != nil {
				continue
			}
			allRx += ib
			allTx += ob
			if strings.HasPrefix(iface, "en") {
				enRx += ib
				enTx += ob
			}
		}
		if enRx > 0 || enTx > 0 {
			return enRx, enTx
		}
		return allRx, allTx
	}

	if data, err := os.ReadFile("/proc/net/dev"); err == nil {
		for _, ln := range strings.Split(string(data), "\n") {
			parts := strings.SplitN(ln, ":", 2)
			if len(parts) != 2 {
				continue
			}
			iface := strings.TrimSpace(parts[0])
			if iface == "" || iface == "lo" {
				continue
			}
			fields := strings.Fields(parts[1])
			if len(fields) < 10 {
				continue
			}
			ib, _ := strconv.ParseUint(fields[0], 10, 64)
			ob, _ := strconv.ParseUint(fields[8], 10, 64)
			rxBytes += ib
			txBytes += ob
		}
	}
	return rxBytes, txBytes
}

func (s *Store) initSystemMonitor() {
	m := &systemMonitor{
		osPretty: readOSPretty(),
		history:  make([]model.SystemMetricPoint, 0, maxMonitorHistory),
		stopCh:   make(chan struct{}),
	}
	s.sysMon = m
	m.sample()
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				m.sample()
			case <-m.stopCh:
				return
			}
		}
	}()
}

func (s *Store) stopSystemMonitor() {
	if s.sysMon != nil {
		s.sysMon.stopOnce.Do(func() {
			close(s.sysMon.stopCh)
		})
	}
}

func (m *systemMonitor) sample() {
	now := time.Now()
	cores := runtime.NumCPU()
	memTotalMB, memUsedMB := readHostMemoryMB()
	var memPct float64
	if memTotalMB > 0 && memUsedMB > 0 {
		memPct = round1(float64(memUsedMB) * 100.0 / float64(memTotalMB))
	}
	load1, load5, load15, loadPct := readLoadAvg(cores)
	rxNow, txNow := readNetBytes()

	// 主机探针可能等待系统命令，采样期间仍允许工作台读取上一份完整快照。
	var cpuPct float64
	var total, idle uint64
	var haveCPUTimes bool
	if runtime.GOOS == "darwin" {
		cpuPct = readDarwinCPUUsedPct(cores)
	} else {
		total, idle, haveCPUTimes = readLinuxCPUTimes()
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if haveCPUTimes {
		if m.lastCPUTotal > 0 && total > m.lastCPUTotal {
			dTotal := total - m.lastCPUTotal
			dIdle := uint64(0)
			if idle >= m.lastCPUIdle {
				dIdle = idle - m.lastCPUIdle
			}
			if dTotal > 0 {
				cpuPct = round1(float64(dTotal-dIdle) * 100.0 / float64(dTotal))
			}
		}
		m.lastCPUTotal = total
		m.lastCPUIdle = idle
	}

	var rxKBps, txKBps float64
	if !m.lastSampleAt.IsZero() {
		sec := now.Sub(m.lastSampleAt).Seconds()
		if sec > 0.2 {
			if rxNow >= m.lastRxBytes {
				rxKBps = round1(float64(rxNow-m.lastRxBytes) / 1024.0 / sec)
			}
			if txNow >= m.lastTxBytes {
				txKBps = round1(float64(txNow-m.lastTxBytes) / 1024.0 / sec)
			}
		}
	}
	m.lastSampleAt = now
	m.lastRxBytes = rxNow
	m.lastTxBytes = txNow

	snap := hostTelemetrySnap{
		cpuPct:     cpuPct,
		memTotalMB: memTotalMB,
		memUsedMB:  memUsedMB,
		memPct:     memPct,
		load1:      load1,
		load5:      load5,
		load15:     load15,
		loadPct:    loadPct,
		netRxKBps:  rxKBps,
		netTxKBps:  txKBps,
		netTotalRx: round2(float64(rxNow) / (1024 * 1024 * 1024)),
		netTotalTx: round2(float64(txNow) / (1024 * 1024 * 1024)),
	}
	m.lastSnap = snap

	pt := model.SystemMetricPoint{
		Time:      now.Format("15:04:05"),
		CPUPct:    cpuPct,
		MemPct:    memPct,
		LoadPct:   loadPct,
		NetRxKBps: rxKBps,
		NetTxKBps: txKBps,
	}
	if len(m.history) >= maxMonitorHistory {
		copy(m.history, m.history[1:])
		m.history[maxMonitorHistory-1] = pt
	} else {
		m.history = append(m.history, pt)
	}
}

func (m *systemMonitor) snapshot() (string, hostTelemetrySnap, []model.SystemMetricPoint) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	hist := make([]model.SystemMetricPoint, len(m.history))
	copy(hist, m.history)
	return m.osPretty, m.lastSnap, hist
}

func readHostMemoryMB() (totalMB, usedMB int64) {
	ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
	defer cancel()

	if runtime.GOOS == "darwin" {
		if out, err := exec.CommandContext(ctx, "sysctl", "-n", "hw.memsize").Output(); err == nil {
			if bytesVal, perr := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64); perr == nil && bytesVal > 0 {
				totalMB = bytesVal / (1024 * 1024)
			}
		}
		if out, err := exec.CommandContext(ctx, "vm_stat").Output(); err == nil {
			pageSize := int64(4096)
			lines := strings.Split(string(out), "\n")
			var activePages, wiredPages, compressedPages int64
			for _, ln := range lines {
				if strings.Contains(ln, "page size of") {
					fields := strings.Fields(ln)
					for _, f := range fields {
						if v, err := strconv.ParseInt(f, 10, 64); err == nil && v >= 4096 {
							pageSize = v
							break
						}
					}
				}
				parsePages := func(prefix string) int64 {
					if !strings.HasPrefix(ln, prefix) {
						return -1
					}
					parts := strings.SplitN(ln, ":", 2)
					if len(parts) != 2 {
						return -1
					}
					numStr := strings.TrimSuffix(strings.TrimSpace(parts[1]), ".")
					v, err := strconv.ParseInt(numStr, 10, 64)
					if err != nil {
						return -1
					}
					return v
				}
				if v := parsePages("Pages active"); v >= 0 {
					activePages = v
				} else if v := parsePages("Pages wired down"); v >= 0 {
					wiredPages = v
				} else if v := parsePages("Pages occupied by compressor"); v >= 0 {
					compressedPages = v
				}
			}
			usedBytes := (activePages + wiredPages + compressedPages) * pageSize
			if usedBytes > 0 {
				usedMB = usedBytes / (1024 * 1024)
			}
		}
		return totalMB, usedMB
	}

	if data, err := os.ReadFile("/proc/meminfo"); err == nil {
		var memTotalKB, memAvailKB int64
		for _, ln := range strings.Split(string(data), "\n") {
			fields := strings.Fields(ln)
			if len(fields) < 2 {
				continue
			}
			val, _ := strconv.ParseInt(fields[1], 10, 64)
			if strings.HasPrefix(ln, "MemTotal:") {
				memTotalKB = val
			} else if strings.HasPrefix(ln, "MemAvailable:") {
				memAvailKB = val
			}
		}
		if memTotalKB > 0 {
			totalMB = memTotalKB / 1024
			if memAvailKB > 0 && memTotalKB >= memAvailKB {
				usedMB = (memTotalKB - memAvailKB) / 1024
			}
		}
	}
	return totalMB, usedMB
}

type sysStatusBizSnap struct {
	InternalUsers      int
	SupplierUsers      int
	ActiveSupplierOrgs int
	SkillCount         int
	MaterialCount      int
	TechKeyCount       int
	CoreTableRows      map[string]int64
}

type sysStatusLogDBSnap struct {
	DBSizeMB        float64
	WALSizeMB       float64
	EngineVersion   string
	JournalMode     string
	PullTotal       int
	PullSuccessRate float64
	PullAvgMs       float64
	LogTableRows    map[string]int64
}

func (s *Store) loadSysStatusBizSnap() (sysStatusBizSnap, error) {
	return cacheLoadData(s, "sys:biz_snap", 2*time.Minute, func() (sysStatusBizSnap, error) {
		var out sysStatusBizSnap
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM users WHERE role = 'admin' OR (dept_code <> 'supplier' AND biz_line <> 'quark_supplier' AND org_id <= 1)`).Scan(&out.InternalUsers)
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM users WHERE role <> 'admin' AND (dept_code = 'supplier' OR biz_line = 'quark_supplier' OR org_id > 1)`).Scan(&out.SupplierUsers)
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM quark_orgs WHERE kind = 'SUPPLIER' AND active = 1`).Scan(&out.ActiveSupplierOrgs)
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM center_skills`).Scan(&out.SkillCount)
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM center_materials`).Scan(&out.MaterialCount)
		_ = s.db.QueryRow(`
			SELECT (SELECT COUNT(*) FROM ai_provider_sites WHERE enabled = 1 AND api_key <> '') +
			       (SELECT COUNT(*) FROM tech_api_keys WHERE enabled = 1) +
			       (SELECT CASE WHEN app_secret <> '' THEN 1 ELSE 0 END FROM configs WHERE id = 1)`).Scan(&out.TechKeyCount)

		coreTables := []string{
			"quark_accounts",
			"quark_account_reviews",
			"quark_authorizations",
			"quark_dedup_keys",
			"books",
			"chapters",
			"jd_contents",
			"biz_databank_items",
			"biz_operation_logs",
		}
		out.CoreTableRows = make(map[string]int64, len(coreTables))
		for _, name := range coreTables {
			var cnt int64
			_ = s.db.QueryRow(`SELECT COUNT(*) FROM ` + name).Scan(&cnt)
			out.CoreTableRows[name] = cnt
		}
		return out, nil
	})
}

func (s *Store) loadSysStatusLogDBSnap() (sysStatusLogDBSnap, error) {
	return cacheLoadDataAndLog(s, "sys:log_db_snap", 15*time.Second, func() (sysStatusLogDBSnap, error) {
		var out sysStatusLogDBSnap
		if s.isPostgres() {
			var pgBytes int64
			_ = s.db.QueryRow(`SELECT pg_database_size(current_database())`).Scan(&pgBytes)
			out.DBSizeMB = round2(float64(pgBytes) / (1024 * 1024))
			_ = s.db.QueryRow(`SHOW server_version`).Scan(&out.EngineVersion)
			out.JournalMode = "MVCC-PG"
		} else {
			dbPath := s.dbPath
			if dbPath == "" {
				dbPath = ResolveDefaultSQLitePath(filepath.Dir(s.dataDir))
			}
			if info, err := os.Stat(dbPath); err == nil {
				out.DBSizeMB = round2(float64(info.Size()) / (1024 * 1024))
			}
			if info, err := os.Stat(dbPath + "-wal"); err == nil {
				out.WALSizeMB = round2(float64(info.Size()) / (1024 * 1024))
			}
			_ = s.db.QueryRow(`SELECT sqlite_version()`).Scan(&out.EngineVersion)
			_ = s.db.QueryRow(`PRAGMA journal_mode`).Scan(&out.JournalMode)
		}

		var pullTotal, pullValid int
		var pullAvg float64
		_ = s.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(CASE WHEN sign_valid = 1 AND status_code = 200 THEN 1 ELSE 0 END), 0), COALESCE(AVG(duration_ms), 0) FROM pull_logs`).Scan(&pullTotal, &pullValid, &pullAvg)
		out.PullTotal = pullTotal
		if pullTotal > 0 {
			out.PullSuccessRate = round1(float64(pullValid) * 100.0 / float64(pullTotal))
			out.PullAvgMs = round1(pullAvg)
		} else {
			out.PullSuccessRate = 100
		}

		out.LogTableRows = map[string]int64{"pull_logs": int64(pullTotal)}
		return out, nil
	})
}

func (s *Store) GetAdminSystemStatus(uptimeSec int64) (model.AdminSystemStatus, error) {
	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "localhost"
	}

	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)

	var osPretty string
	var snap hostTelemetrySnap
	var hist []model.SystemMetricPoint
	if s.sysMon != nil {
		osPretty, snap, hist = s.sysMon.snapshot()
	} else {
		osPretty = readOSPretty()
		hostTotalMB, hostUsedMB := readHostMemoryMB()
		snap.memTotalMB = hostTotalMB
		snap.memUsedMB = hostUsedMB
		if hostTotalMB > 0 && hostUsedMB > 0 {
			snap.memPct = round1(float64(hostUsedMB) * 100.0 / float64(hostTotalMB))
		}
		snap.load1, snap.load5, snap.load15, snap.loadPct = readLoadAvg(runtime.NumCPU())
	}

	var diskTotalGB, diskUsedGB, diskFreeGB, diskUsedPct float64
	var stfs syscall.Statfs_t
	if err := syscall.Statfs(s.dataDir, &stfs); err == nil && stfs.Blocks > 0 {
		bsize := uint64(stfs.Bsize)
		totalBytes := stfs.Blocks * bsize
		freeBytes := stfs.Bavail * bsize
		usedBytes := uint64(0)
		if totalBytes > freeBytes {
			usedBytes = totalBytes - freeBytes
		}
		diskTotalGB = round1(float64(totalBytes) / (1024 * 1024 * 1024))
		diskFreeGB = round1(float64(freeBytes) / (1024 * 1024 * 1024))
		diskUsedGB = round1(float64(usedBytes) / (1024 * 1024 * 1024))
		diskUsedPct = round1(float64(usedBytes) * 100.0 / float64(totalBytes))
	}

	// 每次实时测量 DB Ping 延迟（毫秒），业务大表行数与容量统计则走写代际自动失效缓存，使 5 秒轮询稳定在 < 2 ms
	t0 := time.Now()
	_ = s.db.Ping()
	dbPingMs := round2(float64(time.Since(t0).Microseconds()) / 1000.0)

	bizSnap, _ := s.loadSysStatusBizSnap()
	logDBSnap, _ := s.loadSysStatusLogDBSnap()

	goAllocMB := round2(float64(ms.Alloc) / (1024 * 1024))
	goSysMB := round2(float64(ms.Sys) / (1024 * 1024))
	goroutines := runtime.NumGoroutine()

	out := model.AdminSystemStatus{
		Hostname:           hostname,
		OSArch:             fmt.Sprintf("%s/%s", runtime.GOOS, runtime.GOARCH),
		OSPretty:           osPretty,
		GoVersion:          runtime.Version(),
		PID:                os.Getpid(),
		CPUCores:           runtime.NumCPU(),
		CPUUsedPct:         snap.cpuPct,
		Load1:              snap.load1,
		Load5:              snap.load5,
		Load15:             snap.load15,
		LoadUsedPct:        snap.loadPct,
		Goroutines:         goroutines,
		UptimeSec:          uptimeSec,
		HostMemTotalMB:     snap.memTotalMB,
		HostMemUsedMB:      snap.memUsedMB,
		HostMemUsedPct:     snap.memPct,
		GoMemAllocMB:       goAllocMB,
		GoMemSysMB:         goSysMB,
		DiskTotalGB:        diskTotalGB,
		DiskUsedGB:         diskUsedGB,
		DiskFreeGB:         diskFreeGB,
		DiskUsedPct:        diskUsedPct,
		NetRxKBps:          snap.netRxKBps,
		NetTxKBps:          snap.netTxKBps,
		NetTotalRxGB:       snap.netTotalRx,
		NetTotalTxGB:       snap.netTotalTx,
		DBSizeMB:           logDBSnap.DBSizeMB,
		WALSizeMB:          logDBSnap.WALSizeMB,
		SQLiteVersion:      logDBSnap.EngineVersion,
		JournalMode:        strings.ToUpper(logDBSnap.JournalMode),
		DBPingMs:           dbPingMs,
		InternalUsers:      bizSnap.InternalUsers,
		SupplierUsers:      bizSnap.SupplierUsers,
		ActiveSupplierOrgs: bizSnap.ActiveSupplierOrgs,
		SkillCount:         bizSnap.SkillCount,
		MaterialCount:      bizSnap.MaterialCount,
		TechKeyCount:       bizSnap.TechKeyCount,
		PullTotal:          logDBSnap.PullTotal,
		PullSuccessRate:    logDBSnap.PullSuccessRate,
		PullAvgMs:          logDBSnap.PullAvgMs,
		Tables:             make([]model.TableRowStat, 0, 10),
		History:            hist,
	}

	dbService := model.SystemServiceItem{
		Key:      "sqlite",
		Name:     "SQLite WAL 数据引擎",
		Version:  logDBSnap.EngineVersion,
		Endpoint: out.JournalMode,
		Status:   "running",
		Detail:   fmt.Sprintf("Ping %.2f ms · 库 %.1f MB", dbPingMs, logDBSnap.DBSizeMB),
	}
	if s.isPostgres() {
		dbService.Key = "postgres"
		dbService.Name = "PostgreSQL 云数据库"
		dbService.Endpoint = "MVCC"
	}

	apiEndpoint := ":8080"
	if rawAddr := strings.TrimSpace(os.Getenv("SERVER_ADDR")); rawAddr != "" {
		if idx := strings.LastIndex(rawAddr, ":"); idx >= 0 && idx < len(rawAddr)-1 {
			apiEndpoint = ":" + rawAddr[idx+1:]
		} else {
			apiEndpoint = rawAddr
		}
	}

	out.Services = []model.SystemServiceItem{
		{
			Key:      "go-api",
			Name:     "Go API 核心主服务",
			Version:  strings.TrimPrefix(out.GoVersion, "go"),
			Endpoint: apiEndpoint,
			Status:   "running",
			Detail:   fmt.Sprintf("PID %d · 协程 %d · 堆 %.1f MB", out.PID, goroutines, goAllocMB),
		},
		dbService,
		{
			Key:      "openapi",
			Name:     "API 统一网关（AI / 平台接口）",
			Version:  "HMAC · AI",
			Endpoint: "/sign/* · AI",
			Status:   "running",
			Detail:   fmt.Sprintf("凭证 %d 项 · 成功率 %.1f%%", out.TechKeyCount, out.PullSuccessRate),
		},
		{
			Key:      "scheduler",
			Name:     "多业务隔离调度中心",
			Version:  "4 部门 / 4 项目",
			Endpoint: "RBAC",
			Status:   "running",
			Detail:   fmt.Sprintf("内部 %d 人 · 供应商 %d 家", out.InternalUsers, out.ActiveSupplierOrgs),
		},
	}

	tableDefs := []struct {
		Name  string
		Label string
	}{
		{"quark_accounts", "夸克引入提报账号"},
		{"quark_account_reviews", "夸克终审审核记录"},
		{"quark_authorizations", "夸克达人授权档案"},
		{"quark_dedup_keys", "夸克全局查重主键"},
		{"books", "美团小说书目"},
		{"chapters", "美团小说章节"},
		{"jd_contents", "京东图文与短视频"},
		{"biz_databank_items", "多业务通用数据底库"},
		{"biz_operation_logs", "通用业务操作日志"},
		{"pull_logs", "API 接口调用日志"},
	}
	for _, td := range tableDefs {
		var cnt int64
		if td.Name == "pull_logs" {
			cnt = logDBSnap.LogTableRows[td.Name]
		} else {
			cnt = bizSnap.CoreTableRows[td.Name]
		}
		out.Tables = append(out.Tables, model.TableRowStat{
			Name:  td.Name,
			Label: td.Label,
			Rows:  cnt,
		})
	}

	return out, nil
}

// ==================== 超级管理员：全平台统一操作日志聚合检索 ====================

func logProjectMatches(deptFilter, bizFilter, targetBiz string) bool {
	if bizFilter != "" && bizFilter != "ALL" {
		return targetBiz == bizFilter
	}
	if deptFilter == "" || deptFilter == "ALL" {
		return true
	}
	return model.InferDeptFromProject(targetBiz) == deptFilter
}

func (s *Store) ListAdminOperationLogs(dept, bizLine, category, keyword string, page, pageSize int) (model.AdminOperationLogPage, error) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	kw := strings.TrimSpace(keyword)
	likeKw := "%" + kw + "%"

	out := model.AdminOperationLogPage{
		Items: make([]model.AdminOperationLogItem, 0),
	}

	includeBizLogs := (category == "" || category == "ALL" || category == "import" || category == "audit" || category == "publish" || category == "rule")
	includeQuarkImports := logProjectMatches(dept, bizLine, "quark_account") && (category == "" || category == "ALL" || category == "import")
	includeQuarkExports := logProjectMatches(dept, bizLine, "quark_account") && (category == "" || category == "ALL" || category == "publish")
	includeQuarkReviews := logProjectMatches(dept, bizLine, "quark_account") && (category == "" || category == "ALL" || category == "audit")
	includePullLogs := (category == "" || category == "ALL" || category == "api" || category == "api_platform" || category == "api_ai")

	var totalBiz, totalImp, totalExp, totalRev, totalPull int64

	// 1. 通用业务操作日志（美团小说、京东图文、京东视频、中台配置变更及后续其它项目）
	bizWhere := []string{"1=1"}
	bizArgs := []any{}
	if bizLine != "" && bizLine != "ALL" {
		bizWhere = append(bizWhere, "l.biz_line = ?")
		bizArgs = append(bizArgs, bizLine)
	} else if dept == "ali" {
		bizWhere = append(bizWhere, "l.biz_line = 'quark_account'")
	} else if dept == "meituan" {
		bizWhere = append(bizWhere, "l.biz_line = 'meituan_novel'")
	} else if dept == "jd" {
		bizWhere = append(bizWhere, "l.biz_line IN ('jd_graphic', 'jd_video')")
	} else if dept == "platform" {
		bizWhere = append(bizWhere, "l.biz_line IN ('ai_gateway', 'platform_api')")
	}
	if category != "" && category != "ALL" {
		switch category {
		case "import":
			bizWhere = append(bizWhere, "l.action_type IN ('create', 'update', 'import', 'upload')")
		case "audit":
			bizWhere = append(bizWhere, "l.action_type IN ('audit', 'approve', 'reject', '质检审核', '批量质检', '审核删图', '调整成品图', '审核删资产', '删除视觉资产', '删除实景空镜组', '人工调整SKU图片', 'SKU图片智能筛选', '删除内容', '批量删除内容')")
		case "publish":
			bizWhere = append(bizWhere, "l.action_type IN ('publish', 'online', 'offline', 'export')")
		case "rule":
			bizWhere = append(bizWhere, "l.action_type IN ('rule', 'supplier', 'config')")
		}
	}
	if kw != "" {
		bizWhere = append(bizWhere, "(l.actor_name LIKE ? OR l.target_title LIKE ? OR l.detail LIKE ? OR l.org_name LIKE ?)")
		bizArgs = append(bizArgs, likeKw, likeKw, likeKw, likeKw)
	}
	if includeBizLogs {
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM biz_operation_logs l WHERE `+strings.Join(bizWhere, " AND "), bizArgs...).Scan(&totalBiz)
	}

	// 2. 夸克提报导入批次日志
	impWhere := []string{"1=1"}
	impArgs := []any{}
	if kw != "" {
		impWhere = append(impWhere, "(i.actor_name LIKE ? OR i.filename LIKE ? OR COALESCE(o.name,'') LIKE ?)")
		impArgs = append(impArgs, likeKw, likeKw, likeKw)
	}
	if includeQuarkImports {
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM quark_imports i LEFT JOIN quark_orgs o ON o.id = i.org_id WHERE `+strings.Join(impWhere, " AND "), impArgs...).Scan(&totalImp)
	}

	// 3. 夸克交付导出批次日志
	expWhere := []string{"1=1"}
	expArgs := []any{}
	if kw != "" {
		expWhere = append(expWhere, "(e.actor_name LIKE ? OR e.org_name LIKE ? OR e.note LIKE ?)")
		expArgs = append(expArgs, likeKw, likeKw, likeKw)
	}
	if includeQuarkExports {
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM quark_exports e WHERE `+strings.Join(expWhere, " AND "), expArgs...).Scan(&totalExp)
	}

	// 4. 夸克终审审核记录（30.9 万行，走索引过滤/COUNT）
	revWhere := []string{"1=1"}
	revArgs := []any{}
	if kw != "" {
		revWhere = append(revWhere, "(r.reviewer LIKE ? OR r.note LIKE ? OR COALESCE(o.name,'') LIKE ? OR COALESCE(a.nickname,'') LIKE ? OR COALESCE(a.account_id,'') LIKE ?)")
		revArgs = append(revArgs, likeKw, likeKw, likeKw, likeKw, likeKw)
	}
	if includeQuarkReviews {
		if kw == "" {
			_ = s.db.QueryRow(`SELECT COUNT(*) FROM quark_account_reviews`).Scan(&totalRev)
		} else {
			_ = s.db.QueryRow(`
				SELECT COUNT(*)
				FROM quark_account_reviews r
				LEFT JOIN quark_orgs o ON o.id = r.org_id
				LEFT JOIN quark_accounts a ON a.id = r.account_id
				WHERE `+strings.Join(revWhere, " AND "), revArgs...).Scan(&totalRev)
		}
	}

	// 5. API 接口调用日志（平台拉取/推送接口 + AI 外部大模型调用）
	const (
		isAiPullExpr       = "(p.model_name <> '' OR p.channel LIKE '外部模型%')"
		isPlatformPullExpr = "(p.model_name = '' AND p.channel NOT LIKE '外部模型%')"
	)
	pullWhere := []string{"1=1"}
	pullArgs := []any{}
	switch category {
	case "api_ai":
		pullWhere = append(pullWhere, isAiPullExpr)
	case "api_platform":
		pullWhere = append(pullWhere, isPlatformPullExpr)
	}
	if bizLine == "ai_gateway" {
		pullWhere = append(pullWhere, isAiPullExpr)
	} else if bizLine == "platform_api" {
		pullWhere = append(pullWhere, isPlatformPullExpr)
	} else if bizLine == "meituan_novel" || (dept == "meituan" && (bizLine == "" || bizLine == "ALL")) {
		pullWhere = append(pullWhere, "p.channel LIKE '%美团%' AND "+isPlatformPullExpr)
	} else if bizLine == "quark_account" || (dept == "ali" && (bizLine == "" || bizLine == "ALL")) {
		pullWhere = append(pullWhere, "(p.channel LIKE '%夸克%' OR p.channel LIKE '%阿里%') AND "+isPlatformPullExpr)
	} else if bizLine == "jd_graphic" {
		pullWhere = append(pullWhere, "p.channel LIKE '%京东%' AND p.channel LIKE '%图文%'")
	} else if bizLine == "jd_video" {
		pullWhere = append(pullWhere, "p.channel LIKE '%京东%' AND p.channel LIKE '%视频%'")
	} else if dept == "jd" && (bizLine == "" || bizLine == "ALL") {
		pullWhere = append(pullWhere, "p.channel LIKE '%京东%'")
	}
	if kw != "" {
		pullWhere = append(pullWhere, "(p.channel LIKE ? OR p.endpoint LIKE ? OR p.model_name LIKE ? OR p.task_id LIKE ? OR p.message LIKE ? OR p.client_ip LIKE ? OR p.query LIKE ?)")
		pullArgs = append(pullArgs, likeKw, likeKw, likeKw, likeKw, likeKw, likeKw, likeKw)
	}
	if includePullLogs {
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM pull_logs p WHERE `+strings.Join(pullWhere, " AND "), pullArgs...).Scan(&totalPull)
	}

	out.Total = totalBiz + totalImp + totalExp + totalRev + totalPull
	offset := (page - 1) * pageSize
	if offset >= int(out.Total) && out.Total > 0 {
		return out, nil
	}

	// 单表命中场景：直接走精确 LIMIT/OFFSET 索引分页（支持翻到任意深页）
	activeSources := 0
	if totalBiz > 0 {
		activeSources++
	}
	if totalImp > 0 {
		activeSources++
	}
	if totalExp > 0 {
		activeSources++
	}
	if totalRev > 0 {
		activeSources++
	}
	if totalPull > 0 {
		activeSources++
	}

	fetchBiz := func(limit, off int) error {
		args := append(append([]any{}, bizArgs...), limit, off)
		rows, err := s.db.Query(`
			SELECT l.id, l.biz_line, l.org_name, l.actor_name, l.action_type, l.target_title, l.detail, l.created_at
			FROM biz_operation_logs l
			WHERE `+strings.Join(bizWhere, " AND ")+`
			ORDER BY l.created_at DESC, l.id DESC LIMIT ? OFFSET ?`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id, ts int64
			var bl, orgName, actor, act, target, detail string
			if rows.Scan(&id, &bl, &orgName, &actor, &act, &target, &detail, &ts) == nil {
				meta := findAdminBizMeta(bl)
				cat := "import"
				actLabel := act
				switch act {
				case "audit", "approve", "reject":
					cat = "audit"
					actLabel = "内容审核"
				case "质检审核", "批量质检", "审核删图", "调整成品图", "审核删资产", "删除视觉资产", "删除实景空镜组", "人工调整SKU图片", "SKU图片智能筛选", "删除内容", "批量删除内容":
					cat = "audit"
					actLabel = act
				case "publish", "online", "offline", "export":
					cat = "publish"
					actLabel = "上架发布"
				case "rule", "supplier", "config":
					cat = "rule"
					actLabel = "规则/供应商变更"
				case "create", "update", "import", "upload":
					cat = "import"
					actLabel = "录入/提报"
				}
				if orgName == "" {
					orgName = "贝壳自营"
				}
				out.Items = append(out.Items, model.AdminOperationLogItem{
					ID:           fmt.Sprintf("biz-%d", id),
					DeptCode:     meta.DeptCode,
					DeptLabel:    meta.DeptLabel,
					BizLine:      meta.BizLine,
					ProjectLabel: meta.ProjectLabel,
					OrgName:      orgName,
					ActorName:    actor,
					Category:     cat,
					ActionLabel:  actLabel,
					TargetTitle:  target,
					Detail:       detail,
					CreatedAt:    ts,
				})
			}
		}
		return nil
	}

	fetchImp := func(limit, off int) error {
		args := append(append([]any{}, impArgs...), limit, off)
		rows, err := s.db.Query(`
			SELECT i.id, COALESCE(o.name, '贝壳'), i.actor_name, i.kind, i.filename, i.total, i.accepted, i.rejected, i.duplicates, i.created_at
			FROM quark_imports i
			LEFT JOIN quark_orgs o ON o.id = i.org_id
			WHERE `+strings.Join(impWhere, " AND ")+`
			ORDER BY i.id DESC LIMIT ? OFFSET ?`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id, ts int64
			var orgName, actor, kind, filename string
			var total, accepted, rejected, dup int
			if rows.Scan(&id, &orgName, &actor, &kind, &filename, &total, &accepted, &rejected, &dup, &ts) == nil {
				if actor == "" {
					actor = orgName
				}
				out.Items = append(out.Items, model.AdminOperationLogItem{
					ID:           fmt.Sprintf("qimp-%d", id),
					DeptCode:     "ali",
					DeptLabel:    "阿里业务部",
					BizLine:      "quark_account",
					ProjectLabel: "夸克引入",
					OrgName:      orgName,
					ActorName:    actor,
					Category:     "import",
					ActionLabel:  fmt.Sprintf("提报导入 (%s)", kind),
					TargetTitle:  filename,
					Detail:       fmt.Sprintf("共 %d 条：接收 %d · 驳回 %d · 查重 %d", total, accepted, rejected, dup),
					CreatedAt:    ts,
				})
			}
		}
		return nil
	}

	fetchExp := func(limit, off int) error {
		args := append(append([]any{}, expArgs...), limit, off)
		rows, err := s.db.Query(`
			SELECT e.id, COALESCE(NULLIF(e.org_name, ''), '全机构汇总'), e.actor_name, e.note, e.accepted, e.rejected, e.auto_confirm, e.created_at
			FROM quark_exports e
			WHERE `+strings.Join(expWhere, " AND ")+`
			ORDER BY e.id DESC LIMIT ? OFFSET ?`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id, ts int64
			var orgName, actor, note string
			var accepted, rejected, autoConf int
			if rows.Scan(&id, &orgName, &actor, &note, &accepted, &rejected, &autoConf, &ts) == nil {
				lockText := "预留"
				if autoConf == 1 {
					lockText = "已锁入查重底库"
				}
				detail := fmt.Sprintf("成功导出 %d 条 · 重复过滤 %d 条（%s）", accepted, rejected, lockText)
				if note != "" {
					detail = note + " · " + detail
				}
				out.Items = append(out.Items, model.AdminOperationLogItem{
					ID:           fmt.Sprintf("qexp-%d", id),
					DeptCode:     "ali",
					DeptLabel:    "阿里业务部",
					BizLine:      "quark_account",
					ProjectLabel: "夸克引入",
					OrgName:      orgName,
					ActorName:    actor,
					Category:     "publish",
					ActionLabel:  "客户交付导出",
					TargetTitle:  fmt.Sprintf("交付批次 #%d", id),
					Detail:       detail,
					CreatedAt:    ts,
				})
			}
		}
		return nil
	}

	fetchRev := func(limit, off int) error {
		args := append(append([]any{}, revArgs...), limit, off)
		rows, err := s.db.Query(`
			SELECT r.id, COALESCE(o.name, '未知机构'), r.reviewer, r.decision, r.note, r.created_at,
			       COALESCE(a.platform, ''), COALESCE(a.nickname, ''), COALESCE(a.account_id, '')
			FROM quark_account_reviews r
			LEFT JOIN quark_orgs o ON o.id = r.org_id
			LEFT JOIN quark_accounts a ON a.id = r.account_id
			WHERE `+strings.Join(revWhere, " AND ")+`
			ORDER BY r.id DESC LIMIT ? OFFSET ?`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id, ts int64
			var orgName, actor, decision, note, plat, nick, extID string
			if rows.Scan(&id, &orgName, &actor, &decision, &note, &ts, &plat, &nick, &extID) == nil {
				actLabel := "终审通过"
				if decision == "REJECT" {
					actLabel = "终审驳回"
				}
				target := strings.TrimSpace(nick)
				if target == "" {
					target = fmt.Sprintf("记录#%d", id)
				}
				if plat != "" || extID != "" {
					target = fmt.Sprintf("[%s] %s (%s)", plat, target, extID)
				}
				detail := note
				if detail == "" {
					detail = actLabel
				}
				out.Items = append(out.Items, model.AdminOperationLogItem{
					ID:           fmt.Sprintf("qrev-%d", id),
					DeptCode:     "ali",
					DeptLabel:    "阿里业务部",
					BizLine:      "quark_account",
					ProjectLabel: "夸克引入",
					OrgName:      orgName,
					ActorName:    actor,
					Category:     "audit",
					ActionLabel:  actLabel,
					TargetTitle:  target,
					Detail:       detail,
					CreatedAt:    ts,
				})
			}
		}
		return nil
	}

	fetchPull := func(limit, off int) error {
		args := append(append([]any{}, pullArgs...), limit, off)
		rows, err := s.db.Query(`
			SELECT p.id, p.direction, p.scope_type, p.channel, p.endpoint, p.model_name, p.task_id, p.query, p.client_ip, p.sign_valid, p.status_code, p.message, p.duration_ms, p.created_at
			FROM pull_logs p
			WHERE `+strings.Join(pullWhere, " AND ")+`
			ORDER BY p.created_at DESC, p.id DESC LIMIT ? OFFSET ?`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id, dur, ts int64
			var valid, statusCode int
			var direction, scopeType, channel, endpoint, modelName, taskID, queryStr, clientIP, msg string
			if rows.Scan(&id, &direction, &scopeType, &channel, &endpoint, &modelName, &taskID, &queryStr, &clientIP, &valid, &statusCode, &msg, &dur, &ts) == nil {
				_ = scopeType
				isAi := strings.TrimSpace(modelName) != "" || strings.HasPrefix(channel, "外部模型")
				var deptCode, deptLabel, bLine, projLabel, cat, actLabel, actorName, targetTitle string
				if isAi {
					deptCode = "platform"
					deptLabel = "平台中台"
					bLine = "ai_gateway"
					projLabel = "AI接口"
					cat = "api_ai"
					if statusCode < 400 {
						actLabel = "AI接口调用"
					} else {
						actLabel = "AI调用异常"
					}
					actorName = strings.TrimSpace(clientIP)
					if actorName == "" {
						actorName = "系统网关"
					}
					if strings.TrimSpace(modelName) != "" {
						targetTitle = fmt.Sprintf("%s · %s", strings.TrimSpace(modelName), endpoint)
					} else {
						targetTitle = endpoint
					}
				} else {
					cat = "api_platform"
					switch {
					case strings.Contains(channel, "美团"):
						deptCode, deptLabel, bLine, projLabel = "meituan", "美团业务部", "meituan_novel", "美团小说"
					case strings.Contains(channel, "夸克") || strings.Contains(channel, "阿里"):
						deptCode, deptLabel, bLine, projLabel = "ali", "阿里业务部", "quark_account", "夸克引入"
					case strings.Contains(channel, "京东") && strings.Contains(channel, "视频"):
						deptCode, deptLabel, bLine, projLabel = "jd", "京东业务部", "jd_video", "京东视频"
					case strings.Contains(channel, "京东"):
						deptCode, deptLabel, bLine, projLabel = "jd", "京东业务部", "jd_graphic", "京东图文"
					default:
						deptCode, deptLabel, bLine, projLabel = "platform", "平台中台", "platform_api", "平台接口"
					}
					switch {
					case valid == 0:
						actLabel = "平台验签拦截"
					case statusCode >= 400:
						actLabel = "平台接口异常"
					case direction == "outbound":
						actLabel = "平台数据推送"
					default:
						actLabel = "平台接口拉取"
					}
					if strings.TrimSpace(clientIP) != "" {
						actorName = "IP: " + strings.TrimSpace(clientIP)
					} else {
						actorName = "外部平台"
					}
					targetTitle = endpoint
					if strings.TrimSpace(queryStr) != "" {
						targetTitle = endpoint + "?" + strings.TrimSpace(queryStr)
					}
					runes := []rune(targetTitle)
					if len(runes) > 80 {
						targetTitle = string(runes[:80]) + "..."
					}
				}
				authLabel := "鉴权通过"
				if valid == 0 {
					authLabel = "鉴权失败"
				}
				detail := fmt.Sprintf("状态 %d · %s · 耗时 %dms", statusCode, authLabel, dur)
				if strings.TrimSpace(taskID) != "" {
					detail += fmt.Sprintf(" · 任务 %s", strings.TrimSpace(taskID))
				}
				if strings.TrimSpace(msg) != "" {
					detail += fmt.Sprintf(" · %s", strings.TrimSpace(msg))
				}
				out.Items = append(out.Items, model.AdminOperationLogItem{
					ID:           fmt.Sprintf("api-%d", id),
					DeptCode:     deptCode,
					DeptLabel:    deptLabel,
					BizLine:      bLine,
					ProjectLabel: projLabel,
					OrgName:      channel,
					ActorName:    actorName,
					Category:     cat,
					ActionLabel:  actLabel,
					TargetTitle:  targetTitle,
					Detail:       detail,
					CreatedAt:    ts,
				})
			}
		}
		return nil
	}

	if activeSources == 1 {
		if totalBiz > 0 {
			if err := fetchBiz(pageSize, offset); err != nil {
				return out, err
			}
		} else if totalImp > 0 {
			if err := fetchImp(pageSize, offset); err != nil {
				return out, err
			}
		} else if totalExp > 0 {
			if err := fetchExp(pageSize, offset); err != nil {
				return out, err
			}
		} else if totalRev > 0 {
			if err := fetchRev(pageSize, offset); err != nil {
				return out, err
			}
		} else if totalPull > 0 {
			if err := fetchPull(pageSize, offset); err != nil {
				return out, err
			}
		}
		return out, nil
	}

	fetchCap := offset + pageSize
	if fetchCap > 1000 {
		fetchCap = 1000
	}
	if totalBiz > 0 {
		if err := fetchBiz(fetchCap, 0); err != nil {
			return out, err
		}
	}
	if totalImp > 0 {
		if err := fetchImp(fetchCap, 0); err != nil {
			return out, err
		}
	}
	if totalExp > 0 {
		if err := fetchExp(fetchCap, 0); err != nil {
			return out, err
		}
	}
	if totalRev > 0 {
		if err := fetchRev(fetchCap, 0); err != nil {
			return out, err
		}
	}
	if totalPull > 0 {
		if err := fetchPull(fetchCap, 0); err != nil {
			return out, err
		}
	}

	sort.Slice(out.Items, func(i, j int) bool {
		return out.Items[i].CreatedAt > out.Items[j].CreatedAt
	})
	if offset >= len(out.Items) {
		out.Items = []model.AdminOperationLogItem{}
		return out, nil
	}
	end := offset + pageSize
	if end > len(out.Items) {
		end = len(out.Items)
	}
	out.Items = out.Items[offset:end]
	return out, nil
}
