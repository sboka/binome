package api

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/json"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"binome/internal/model"
	"binome/internal/rdp"
	"github.com/gorilla/websocket"
)

func TestRDPTokenAndWebSocketProxy(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	// Start mock X.224 + TLS RDP server.
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "mock-rdp-api"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	certDER, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatalf("create cert: %v", err)
	}
	tlsCert := tls.Certificate{Certificate: [][]byte{certDER}, PrivateKey: priv}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen mock RDP: %v", err)
	}
	defer ln.Close()

	_, portStr, _ := net.SplitHostPort(ln.Addr().String())
	portNum, _ := strconv.Atoi(portStr)

	x224Resp := make([]byte, 19)
	x224Resp[0] = 0x03
	binary.BigEndian.PutUint16(x224Resp[2:4], 19)
	x224Resp[4] = 0x0e
	x224Resp[5] = 0xd0
	x224Resp[11] = 0x02

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		buf := make([]byte, 64)
		_, _ = conn.Read(buf)
		_, _ = conn.Write(x224Resp)
		tlsConn := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{tlsCert}})
		if err := tlsConn.Handshake(); err != nil {
			return
		}
		defer tlsConn.Close()
		_, _ = io.Copy(tlsConn, tlsConn)
	}()

	// Save an RDP session and an SSH session.
	rdpSess := &model.Session{
		ID:       "rdp-test-1",
		Name:     "WinBox",
		Protocol: model.ProtocolRDP,
		Host:     "127.0.0.1",
		Port:     portNum,
		Username: "Administrator",
		Password: "super-secret-password",
	}
	if err := srv.db.SaveSession(rdpSess); err != nil {
		t.Fatalf("save rdp session: %v", err)
	}
	sshSess := &model.Session{
		ID:       "ssh-test-1",
		Name:     "LinuxBox",
		Protocol: model.ProtocolSSH,
		Host:     "127.0.0.1",
		Port:     22,
		Username: "root",
	}
	if err := srv.db.SaveSession(sshSess); err != nil {
		t.Fatalf("save ssh session: %v", err)
	}

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. Non-RDP session must be rejected by POST /api/rdp/{id}/token.
	res, err := http.Post(ts.URL+"/api/rdp/ssh-test-1/token", "application/json", nil)
	if err != nil {
		t.Fatalf("post ssh token: %v", err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-RDP session, got %d", res.StatusCode)
	}

	// 2. Request single-use token for RDP session.
	res, err = http.Post(ts.URL+"/api/rdp/rdp-test-1/token", "application/json", nil)
	if err != nil {
		t.Fatalf("post rdp token: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", res.StatusCode)
	}
	if cc := res.Header.Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("expected Cache-Control: no-store, got %q", cc)
	}
	var tokResp struct {
		Token       string `json:"token"`
		SessionID   string `json:"session_id"`
		HasPassword bool   `json:"has_password"`
		Password    string `json:"password"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(res.Body).Decode(&tokResp); err != nil {
		t.Fatalf("decode token response: %v", err)
	}
	if tokResp.Token == "" || tokResp.SessionID != "rdp-test-1" || !tokResp.HasPassword || tokResp.Password != "super-secret-password" {
		t.Fatalf("unexpected token response: %+v", tokResp)
	}

	// 3. Connect to /ws/rdp/rdp-test-1 using the issued token.
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/rdp/rdp-test-1"
	ws, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial ws rdp: %v", err)
	}
	defer ws.Close()

	reqDER, _ := (&rdp.RDCleanPathPdu{
		Version:           rdp.Version1,
		Destination:       "attacker.invalid:3389",
		ProxyAuth:         tokResp.Token,
		X224ConnectionPdu: []byte{0x03, 0x00, 0x00, 0x0b, 0x06, 0xe0, 0x00, 0x00, 0x00, 0x00, 0x00},
	}).MarshalDER()
	if err := ws.WriteMessage(websocket.BinaryMessage, reqDER); err != nil {
		t.Fatalf("write request PDU: %v", err)
	}

	_, respBytes, err := ws.ReadMessage()
	if err != nil {
		t.Fatalf("read response PDU: %v", err)
	}
	respPdu, err := rdp.UnmarshalRDCleanPathPdu(respBytes)
	if err != nil {
		t.Fatalf("unmarshal response PDU: %v", err)
	}
	if respPdu.Error != nil {
		t.Fatalf("unexpected error PDU: %+v", respPdu.Error)
	}
	if !bytes.Equal(respPdu.X224ConnectionPdu, x224Resp) {
		t.Fatalf("x224 response mismatch")
	}

	// Relay ping-pong
	msg := []byte("rdp-relay-ok")
	_ = ws.WriteMessage(websocket.BinaryMessage, msg)
	_, echoed, err := ws.ReadMessage()
	if err != nil || !bytes.Equal(echoed, msg) {
		t.Fatalf("relay echo failed: err=%v echoed=%q", err, string(echoed))
	}
	_ = ws.Close()

	// 4. Replaying the same single-use token must fail with an RDCleanPathErr PDU.
	ws2, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial ws2: %v", err)
	}
	defer ws2.Close()
	_ = ws2.WriteMessage(websocket.BinaryMessage, reqDER)
	_, errBytes, err := ws2.ReadMessage()
	if err != nil {
		t.Fatalf("read replay error PDU: %v", err)
	}
	errPdu, err := rdp.UnmarshalRDCleanPathPdu(errBytes)
	if err != nil {
		t.Fatalf("unmarshal replay error PDU: %v", err)
	}
	if errPdu.Error == nil || errPdu.Error.ErrorCode != rdp.ErrCodeRevoked {
		t.Fatalf("expected ErrCodeRevoked on token replay, got %+v", errPdu.Error)
	}
}
