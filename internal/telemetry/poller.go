package telemetry

import (
	"bufio"
	"bytes"
	"strconv"
	"strings"
	"sync"
	"time"

	"binome/internal/model"
	"golang.org/x/crypto/ssh"
)

type Poller struct {
	client    *ssh.Client
	interval  time.Duration
	stopCh    chan struct{}
	triggerCh chan struct{}
	mu        sync.Mutex
	lastCPU   cpuRaw
	lastNet   netRaw
	lastTime  time.Time
	onUpdate  func(data model.HostTelemetry)
}

type cpuRaw struct {
	idle  uint64
	total uint64
}

type netRaw struct {
	rxBytes uint64
	txBytes uint64
}

func NewPoller(client *ssh.Client, interval time.Duration, onUpdate func(model.HostTelemetry)) *Poller {
	if interval < 1*time.Second {
		interval = 3 * time.Second
	}
	return &Poller{
		client:    client,
		interval:  interval,
		stopCh:    make(chan struct{}),
		triggerCh: make(chan struct{}, 1),
		onUpdate:  onUpdate,
	}
}

// Trigger prompts an immediate out-of-band CWD inspection (e.g. after Enter key).
func (p *Poller) Trigger() {
	select {
	case p.triggerCh <- struct{}{}:
	default:
	}
}

func (p *Poller) Start() {
	go func() {
		ticker := time.NewTicker(p.interval)
		defer ticker.Stop()

		// Run immediate first probe
		p.probe()

		for {
			select {
			case <-ticker.C:
				p.probe()
			case <-p.triggerCh:
				// Brief sleep allowing shell 'cd' to complete before inspecting /proc
				time.Sleep(150 * time.Millisecond)
				p.probe()
			case <-p.stopCh:
				return
			}
		}
	}()
}

func (p *Poller) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	select {
	case <-p.stopCh:
	default:
		close(p.stopCh)
	}
}

func (p *Poller) probe() {
	sess, err := p.client.NewSession()
	if err != nil {
		return
	}
	defer sess.Close()

	// Lightweight combined probe command with precise PTS-attached shell and descendant CWD discovery
	cmd := "cat /proc/meminfo /proc/loadavg /proc/uptime 2>/dev/null; echo '---STAT---'; cat /proc/stat 2>/dev/null; echo '---NET---'; cat /proc/net/dev 2>/dev/null; echo '---DF---'; df -P -k / 2>/dev/null; echo '---CWD---'; target=\"\"; ppid=$(ps -o ppid= -p $$ 2>/dev/null | tr -d ' '); [ -z \"$ppid\" ] && ppid=$(awk '{print $4}' /proc/$$/stat 2>/dev/null); if [ -n \"$ppid\" ]; then for p in $(ps -o pid=,ppid=,tty= 2>/dev/null | awk -v p=\"$ppid\" '$2 == p && $3 ~ /pts/ {print $1}'); do if [ \"$p\" != \"$$\" ] && [ -d \"/proc/$p\" ]; then target=\"$p\"; break; fi; done; fi; if [ -z \"$target\" ]; then target=$(ps -o pid=,tty=,comm= 2>/dev/null | awk '$2 ~ /pts/ && $3 ~ /^(bash|zsh|sh|fish|ash|dash|csh|tcsh|sudo|su)$/ {print $1}' | tail -1); fi; if [ -z \"$target\" ]; then for f in /proc/[0-9]*/fd/0; do t=$(readlink \"$f\" 2>/dev/null); case \"$t\" in /dev/pts/*) p=$(echo \"$f\" | cut -d/ -f3); if [ \"$p\" != \"$$\" ] && [ -d \"/proc/$p\" ]; then comm=$(cat /proc/$p/comm 2>/dev/null); case \"$comm\" in bash*|zsh*|sh*|fish*|ash*|dash*|sudo*|su*) target=\"$p\"; break;; esac; fi;; esac; done; fi; if [ -n \"$target\" ]; then curr=\"$target\"; is_elevated=0; for iter in 1 2 3 4 5; do comm=$(cat /proc/$curr/comm 2>/dev/null); case \"$comm\" in sudo*|su*) is_elevated=1;; esac; child=$(ps -o pid=,ppid= 2>/dev/null | awk -v p=\"$curr\" '$2 == p {print $1}' | tail -1); [ -z \"$child\" ] && child=$(awk -v p=\"$curr\" '$4 == p {print $1}' /proc/[0-9]*/stat 2>/dev/null | tail -1); if [ -n \"$child\" ] && [ -d \"/proc/$child\" ]; then curr=\"$child\"; else break; fi; done; cwd=\"\"; if [ \"$is_elevated\" -eq 1 ]; then case \"$(cat /proc/$curr/comm 2>/dev/null)\" in sudo*|su*) ;; *) cwd=$(readlink \"/proc/$curr/cwd\" 2>/dev/null);; esac; else cwd=$(readlink \"/proc/$curr/cwd\" 2>/dev/null || (pwdx \"$curr\" 2>/dev/null | cut -d: -f2 | tr -d ' ')); fi; echo \"$cwd\"; fi"
out, err := sess.Output(cmd)
	if err != nil && len(out) == 0 {
		return
	}

	metrics := p.parse(out)
	if p.onUpdate != nil {
		p.onUpdate(metrics)
	}
}

func (p *Poller) parse(output []byte) model.HostTelemetry {
	var telem model.HostTelemetry
	now := time.Now()

	sections := bytes.Split(output, []byte("\n---"))
	mainPart := string(sections[0])

	scanner := bufio.NewScanner(strings.NewReader(mainPart))
	var memTotal, memAvailable uint64
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "MemTotal:") {
			memTotal = parseKBValue(line) * 1024
		} else if strings.HasPrefix(line, "MemAvailable:") {
			memAvailable = parseKBValue(line) * 1024
		} else if !strings.Contains(line, ":") && len(strings.Fields(line)) >= 2 {
			// /proc/loadavg or /proc/uptime
			fields := strings.Fields(line)
			if len(fields) >= 5 && strings.Contains(fields[3], "/") {
				telem.LoadAvg1, _ = strconv.ParseFloat(fields[0], 64)
				telem.LoadAvg5, _ = strconv.ParseFloat(fields[1], 64)
				telem.LoadAvg15, _ = strconv.ParseFloat(fields[2], 64)
			} else if len(fields) >= 2 {
				uptimeSec, _ := strconv.ParseFloat(fields[0], 64)
				telem.UptimeSeconds = uint64(uptimeSec)
			}
		}
	}

	if memTotal > 0 {
		telem.RAMTotalBytes = memTotal
		telem.RAMUsedBytes = memTotal - memAvailable
		telem.RAMPercent = float64(telem.RAMUsedBytes) / float64(memTotal) * 100.0
	}

	for _, sec := range sections[1:] {
		s := string(sec)
		if strings.HasPrefix(s, "STAT---") {
			telem.CPUPercent = p.parseCPU(s)
		} else if strings.HasPrefix(s, "NET---") {
			telem.NetRxBytesSec, telem.NetTxBytesSec = p.parseNet(s, now)
		} else if strings.HasPrefix(s, "DF---") {
			telem.DiskTotalBytes, telem.DiskUsedBytes, telem.DiskPercent = parseDF(s)
		} else if strings.HasPrefix(s, "CWD---") {
			lines := strings.Split(s, "\n")
			for _, l := range lines[1:] {
				trimmed := strings.TrimSpace(l)
				if trimmed != "" && strings.HasPrefix(trimmed, "/") {
					telem.CWD = trimmed
					break
				}
			}
		}
	}

	p.lastTime = now
	return telem
}

func (p *Poller) parseCPU(content string) float64 {
	scanner := bufio.NewScanner(strings.NewReader(content))
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "cpu ") {
			fields := strings.Fields(line)[1:]
			if len(fields) < 4 {
				return 0
			}
			var total, idle uint64
			for i, f := range fields {
				val, _ := strconv.ParseUint(f, 10, 64)
				total += val
				if i == 3 { // idle
					idle = val
				}
			}

			p.mu.Lock()
			defer p.mu.Unlock()
			diffTotal := total - p.lastCPU.total
			diffIdle := idle - p.lastCPU.idle
			p.lastCPU = cpuRaw{idle: idle, total: total}

			if diffTotal > 0 && diffTotal >= diffIdle {
				return float64(diffTotal-diffIdle) / float64(diffTotal) * 100.0
			}
			break
		}
	}
	return 0
}

func (p *Poller) parseNet(content string, now time.Time) (rxRate, txRate uint64) {
	scanner := bufio.NewScanner(strings.NewReader(content))
	var totalRx, totalTx uint64

	for scanner.Scan() {
		line := scanner.Text()
		if !strings.Contains(line, ":") {
			continue
		}
		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}
		iface := strings.TrimSpace(parts[0])
		if iface == "lo" {
			continue
		}

		fields := strings.Fields(parts[1])
		if len(fields) >= 9 {
			rx, _ := strconv.ParseUint(fields[0], 10, 64)
			tx, _ := strconv.ParseUint(fields[8], 10, 64)
			totalRx += rx
			totalTx += tx
		}
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	duration := now.Sub(p.lastTime).Seconds()
	if duration > 0 && p.lastNet.rxBytes > 0 && totalRx >= p.lastNet.rxBytes {
		rxRate = uint64(float64(totalRx-p.lastNet.rxBytes) / duration)
		txRate = uint64(float64(totalTx-p.lastNet.txBytes) / duration)
	}
	p.lastNet = netRaw{rxBytes: totalRx, txBytes: totalTx}
	return rxRate, txRate
}

func parseDF(content string) (total, used uint64, percent float64) {
	lines := strings.Split(content, "\n")
	for _, l := range lines {
		fields := strings.Fields(l)
		if len(fields) >= 6 && (fields[5] == "/" || fields[5] == "/root") {
			t, _ := strconv.ParseUint(fields[1], 10, 64)
			u, _ := strconv.ParseUint(fields[2], 10, 64)
			total = t
			used = u
			if total > 0 {
				percent = float64(used) / float64(total) * 100.0
			}
			return
		}
	}
	return
}

func parseKBValue(line string) uint64 {
	fields := strings.Fields(line)
	if len(fields) >= 2 {
		val, _ := strconv.ParseUint(fields[1], 10, 64)
		return val
	}
	return 0
}

// CollectSnapshot performs an on-demand telemetry probe on the remote SSH host,
// sampling CPU and network counters across a short interval for accurate instantaneous rates.
func CollectSnapshot(client *ssh.Client) (model.HostTelemetry, error) {
	p := &Poller{client: client}
	probeCmd := "cat /proc/meminfo /proc/loadavg /proc/uptime 2>/dev/null; echo '---STAT---'; cat /proc/stat 2>/dev/null; echo '---NET---'; cat /proc/net/dev 2>/dev/null; echo '---DF---'; df -P -k / 2>/dev/null"

	sess1, err := client.NewSession()
	if err != nil {
		return model.HostTelemetry{}, err
	}
out1, err := sess1.Output(probeCmd)
	sess1.Close()
	if err != nil && len(out1) == 0 {
		return model.HostTelemetry{}, err
	}
	_ = p.parse(out1)

	time.Sleep(150 * time.Millisecond)

	sess2, err := client.NewSession()
	if err != nil {
		return p.parse(out1), nil
	}
	out2, err := sess2.Output(probeCmd)
	sess2.Close()
	if err != nil {
		return p.parse(out1), nil
	}
	return p.parse(out2), nil
}
