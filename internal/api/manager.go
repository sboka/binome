package api

import (
	"fmt"
	"sync"
	"time"

	"binome/internal/model"
	sftp_pkg "binome/internal/sftp"
	ssh_pkg "binome/internal/ssh"
	telemetry_pkg "binome/internal/telemetry"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// ActiveConnection tracks a live session containing the SSH PTY, SFTP client, and telemetry poller.
type ActiveConnection struct {
	ID          string                   `json:"id"`
	Session     *model.Session           `json:"session"`
	Terminal    *ssh_pkg.TerminalSession `json:"-"`
	SFTP        *sftp_pkg.Service        `json:"-"`
	Telemetry   *telemetry_pkg.Poller    `json:"-"`
	CurrentDir  string                   `json:"current_dir"`
	LastMetrics model.HostTelemetry      `json:"last_metrics"`
	CreatedAt   time.Time                `json:"created_at"`

	lastTerminalCwdTime time.Time
	wsConn              *websocket.Conn
	wsMu                sync.Mutex
	mu                  sync.RWMutex
	closed              bool
}

// WriteWSJSON safely writes a JSON payload to the connected WebSocket.
func (c *ActiveConnection) WriteWSJSON(v interface{}) error {
	c.wsMu.Lock()
	defer c.wsMu.Unlock()
	if c.wsConn == nil || c.closed {
		return nil
	}
	return c.wsConn.WriteJSON(v)
}

// WriteWSBinary safely writes a binary slice to the connected WebSocket.
func (c *ActiveConnection) WriteWSBinary(data []byte) error {
	c.wsMu.Lock()
	defer c.wsMu.Unlock()
	if c.wsConn == nil || c.closed {
		return nil
	}
	return c.wsConn.WriteMessage(websocket.BinaryMessage, data)
}

// SetWS attaches an active WebSocket to this connection.
func (c *ActiveConnection) SetWS(conn *websocket.Conn) {
	c.wsMu.Lock()
	defer c.wsMu.Unlock()
	c.wsConn = conn
}

// TriggerCWDProbe triggers an on-demand out-of-band CWD check.
func (c *ActiveConnection) TriggerCWDProbe() {
	if c.Telemetry != nil {
		c.Telemetry.Trigger()
	}
}

// Close closes all underlying SSH, SFTP, Telemetry, and WebSocket resources.
func (c *ActiveConnection) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	c.closed = true

	if c.Telemetry != nil {
		c.Telemetry.Stop()
	}
	if c.SFTP != nil {
		_ = c.SFTP.Close()
	}
	if c.Terminal != nil {
		_ = c.Terminal.Close()
	}
	c.wsMu.Lock()
	if c.wsConn != nil {
		_ = c.wsConn.Close()
		c.wsConn = nil
	}
	c.wsMu.Unlock()
}

// Manager manages all active SSH and SFTP connections.
type Manager struct {
	connections map[string]*ActiveConnection
	mu          sync.RWMutex
}

func NewManager() *Manager {
	return &Manager{
		connections: make(map[string]*ActiveConnection),
	}
}

// Create establishes a new unified SSH PTY, SFTP, and Telemetry connection.
func (m *Manager) Create(sess *model.Session, cols, rows int) (*ActiveConnection, error) {
	connID := uuid.New().String()

	initialDir := ""
	if sess.Username == "root" {
		initialDir = "/root"
	} else if sess.Username != "" {
		initialDir = "/home/" + sess.Username
	}

	conn := &ActiveConnection{
		ID:         connID,
		Session:    sess,
		CurrentDir: initialDir,
		CreatedAt:  time.Now(),
	}

	// 1. Establish SSH PTY Session with OSC 7 CWD hook
	term, err := ssh_pkg.Connect(sess, cols, rows, func(newCwd string) {
		conn.mu.Lock()
		conn.CurrentDir = newCwd
		conn.lastTerminalCwdTime = time.Now()
		conn.mu.Unlock()

		// Real-time OSC 7 notification to frontend
		_ = conn.WriteWSJSON(map[string]interface{}{
			"type": "cwd",
			"path": newCwd,
		})
	})
	if err != nil {
		return nil, fmt.Errorf("failed to connect SSH PTY: %w", err)
	}
	conn.Terminal = term

	// 2. Reuse SSH client for SFTP Service
	sshClient := term.Client()
	sftpSvc, err := sftp_pkg.NewService(sshClient)
	if err == nil {
		conn.SFTP = sftpSvc
		if realHome, hErr := sftpSvc.Getwd(); hErr == nil && realHome != "" {
			conn.CurrentDir = realHome
		} else if realPath, pErr := sftpSvc.RealPath("."); pErr == nil && realPath != "" {
			conn.CurrentDir = realPath
		}
	}

	// 3. Reuse SSH client for Out-Of-Band Telemetry Poller
	telemetryPoller := telemetry_pkg.NewPoller(sshClient, 3*time.Second, func(telem model.HostTelemetry) {
		conn.mu.Lock()
		conn.LastMetrics = telem
		cwdChanged := false
		// Only allow background telemetry poller to update CWD if it is not empty
		// and the real-time terminal stream has not explicitly updated CWD within the last 6 seconds
		if telem.CWD != "" && telem.CWD != conn.CurrentDir && time.Since(conn.lastTerminalCwdTime) > 6*time.Second {
			conn.CurrentDir = telem.CWD
			cwdChanged = true
		}
		conn.mu.Unlock()

		_ = conn.WriteWSJSON(map[string]interface{}{
			"type": "telemetry",
			"data": telem,
		})

		if cwdChanged {
			_ = conn.WriteWSJSON(map[string]interface{}{
				"type": "cwd",
				"path": telem.CWD,
			})
		}
	})
	telemetryPoller.Start()
	conn.Telemetry = telemetryPoller

	m.mu.Lock()
	m.connections[connID] = conn
	m.mu.Unlock()

	return conn, nil
}

func (m *Manager) Get(id string) (*ActiveConnection, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	conn, ok := m.connections[id]
	return conn, ok
}

func (m *Manager) Remove(id string) {
	m.mu.Lock()
	conn, ok := m.connections[id]
	if ok {
		delete(m.connections, id)
	}
	m.mu.Unlock()

	if ok && conn != nil {
		conn.Close()
	}
}

// CloseAll gracefully closes all active SSH, SFTP, Telemetry, and WebSocket connections.
func (m *Manager) CloseAll() {
	m.mu.Lock()
	conns := make([]*ActiveConnection, 0, len(m.connections))
	for id, conn := range m.connections {
		conns = append(conns, conn)
		delete(m.connections, id)
	}
	m.mu.Unlock()

	for _, conn := range conns {
		if conn != nil {
			conn.Close()
		}
	}
}

// wsWriter bridges SSH stdout to WebSocket binary messages
type wsWriter struct {
	conn *ActiveConnection
}

func (w *wsWriter) Write(p []byte) (int, error) {
	err := w.conn.WriteWSBinary(p)
	if err != nil {
		return 0, err
	}
	return len(p), nil
}
