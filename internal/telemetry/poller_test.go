package telemetry

import (
	"encoding/json"
	"math"
	"testing"
	"time"
)

func TestPollerParseAndJSONContract(t *testing.T) {
	p := NewPoller(nil, 3*time.Second, nil)

	sample1 := []byte(`MemTotal:        8192000 kB
MemFree:         2048000 kB
MemAvailable:    4096000 kB
0.42 0.35 0.28 1/245 1234
3661.50 7000.00
---STAT---
cpu  1000 0 500 8500 0 0 0 0 0 0
---NET---
Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo:   50000     100    0    0    0     0          0         0    50000     100    0    0    0     0       0          0
  eth0: 1000000    1000    0    0    0     0          0         0  2000000    1500    0    0    0     0       0          0
---DF---
Filesystem     1B-blocks        Used   Available Use% Mounted on
/dev/root    64000000000 16000000000 48000000000  25% /
---CWD---
/var/log/nginx
`)

	m1 := p.parse(sample1)
	if m1.RAMTotalBytes != 8192000*1024 {
		t.Fatalf("expected RAMTotalBytes %d, got %d", 8192000*1024, m1.RAMTotalBytes)
	}
	if m1.RAMUsedBytes != 4096000*1024 {
		t.Fatalf("expected RAMUsedBytes %d, got %d", 4096000*1024, m1.RAMUsedBytes)
	}
	if math.Abs(m1.RAMPercent-50.0) > 0.01 {
		t.Fatalf("expected RAMPercent 50.0, got %f", m1.RAMPercent)
	}
	if math.Abs(m1.DiskPercent-25.0) > 0.01 {
		t.Fatalf("expected DiskPercent 25.0, got %f", m1.DiskPercent)
	}
	if m1.UptimeSeconds != 3661 {
		t.Fatalf("expected UptimeSeconds 3661, got %d", m1.UptimeSeconds)
	}
	if math.Abs(m1.LoadAvg1-0.42) > 0.01 || math.Abs(m1.LoadAvg5-0.35) > 0.01 || math.Abs(m1.LoadAvg15-0.28) > 0.01 {
		t.Fatalf("unexpected load averages: %f, %f, %f", m1.LoadAvg1, m1.LoadAvg5, m1.LoadAvg15)
	}
	if m1.CWD != "/var/log/nginx" {
		t.Fatalf("expected CWD /var/log/nginx, got %q", m1.CWD)
	}

	// Simulate second sample 1 second later to verify CPU delta and Net RX/TX rates
	p.lastTime = time.Now().Add(-1 * time.Second)
	sample2 := []byte(`MemTotal:        8192000 kB
MemAvailable:    4096000 kB
0.50 0.40 0.30 1/245 1235
3662.50 7001.00
---STAT---
cpu  1250 0 750 9000 0 0 0 0 0 0
---NET---
  eth0: 1102400    1100    0    0    0     0          0         0  2204800    1600    0    0    0     0       0          0
---DF---
/dev/root    64000000000 16000000000 48000000000  25% /
---CWD---
/etc/ssh
`)

	m2 := p.parse(sample2)
	// Total delta: (1250+750+9000) - (1000+500+8500) = 11000 - 10000 = 1000
	// Idle delta: 9000 - 8500 = 500 -> Active = 500/1000 = 50%
	if math.Abs(m2.CPUPercent-50.0) > 0.1 {
		t.Fatalf("expected CPUPercent 50.0, got %f", m2.CPUPercent)
	}
	if m2.NetRxBytesSec == 0 || m2.NetTxBytesSec == 0 {
		t.Fatalf("expected non-zero network rates, got rx=%d tx=%d", m2.NetRxBytesSec, m2.NetTxBytesSec)
	}
	if m2.CWD != "/etc/ssh" {
		t.Fatalf("expected CWD /etc/ssh, got %q", m2.CWD)
	}

	// Verify JSON serialization contract matches TelemetryBar.vue expectations
	rawJSON, err := json.Marshal(m2)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	var payload map[string]interface{}
	if err := json.Unmarshal(rawJSON, &payload); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	requiredKeys := []string{
		"cpu_percent",
		"ram_used_bytes",
		"ram_total_bytes",
		"ram_percent",
		"disk_used_bytes",
		"disk_total_bytes",
		"disk_percent",
		"net_rx_bytes_sec",
		"net_tx_bytes_sec",
		"uptime_seconds",
		"load_avg_1",
		"load_avg_5",
		"load_avg_15",
	}
	for _, k := range requiredKeys {
		if _, ok := payload[k]; !ok {
			t.Errorf("missing expected JSON key %q in serialized HostTelemetry", k)
		}
	}
}
