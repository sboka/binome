package rdp

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/binary"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestRDCleanPathPduRoundTrip_Request(t *testing.T) {
	x224Req := []byte{
		0x03, 0x00, 0x00, 0x13, // TPKT header (len=19)
		0x0e, 0xe0, 0x00, 0x00, 0x00, 0x00, 0x00, // X.224 CR
		0x01, 0x00, 0x08, 0x00, 0x03, 0x00, 0x00, 0x00, // RDP_NEG_REQ (TLS+CredSSP)
	}
	orig := &RDCleanPathPdu{
		Version:           Version1,
		Destination:       "10.0.0.42:3389",
		ProxyAuth:         "tok_secret_123",
		PreconnectionBlob: "pcb-test",
		X224ConnectionPdu: x224Req,
	}

	derBytes, err := orig.MarshalDER()
	if err != nil {
		t.Fatalf("MarshalDER failed: %v", err)
	}

	// Verify outer SEQUENCE and EXPLICIT UTF8String tags match IronRDP's Rust der crate.
	var seq asn1.RawValue
	if _, err := asn1.Unmarshal(derBytes, &seq); err != nil {
		t.Fatalf("unmarshal outer sequence: %v", err)
	}
	if seq.Tag != asn1.TagSequence || !seq.IsCompound {
		t.Fatalf("expected compound SEQUENCE, got tag=%d compound=%v", seq.Tag, seq.IsCompound)
	}
	// Walk context-specific tags and verify UTF8String (0x0C) on string fields.
	inner := seq.Bytes
	var seenTags []int
	for len(inner) > 0 {
		var f asn1.RawValue
		inner, err = asn1.Unmarshal(inner, &f)
		if err != nil {
			t.Fatalf("unmarshal field: %v", err)
		}
		if f.Class != asn1.ClassContextSpecific || !f.IsCompound {
			t.Fatalf("expected EXPLICIT context-specific tag, got class=%d tag=%d compound=%v", f.Class, f.Tag, f.IsCompound)
		}
		seenTags = append(seenTags, f.Tag)
		if f.Tag == 2 || f.Tag == 3 || f.Tag == 5 {
			var strVal asn1.RawValue
			if _, err := asn1.Unmarshal(f.Bytes, &strVal); err != nil {
				t.Fatalf("unmarshal inner string for tag %d: %v", f.Tag, err)
			}
			if strVal.Tag != asn1.TagUTF8String {
				t.Fatalf("tag [%d]: expected UTF8String (12), got tag %d", f.Tag, strVal.Tag)
			}
		}
	}
	wantTags := []int{0, 2, 3, 5, 6}
	if len(seenTags) != len(wantTags) {
		t.Fatalf("tags mismatch: got %v, want %v", seenTags, wantTags)
	}
	for i := range wantTags {
		if seenTags[i] != wantTags[i] {
			t.Fatalf("tag[%d]: got %d, want %d", i, seenTags[i], wantTags[i])
		}
	}

	decoded, err := UnmarshalRDCleanPathPdu(derBytes)
	if err != nil {
		t.Fatalf("UnmarshalRDCleanPathPdu failed: %v", err)
	}
	if decoded.Version != orig.Version ||
		decoded.Destination != orig.Destination ||
		decoded.ProxyAuth != orig.ProxyAuth ||
		decoded.PreconnectionBlob != orig.PreconnectionBlob ||
		!bytes.Equal(decoded.X224ConnectionPdu, orig.X224ConnectionPdu) {
		t.Fatalf("round-trip mismatch:\ngot:  %+v\nwant: %+v", decoded, orig)
	}
}

func TestRDCleanPathPduRoundTrip_Response(t *testing.T) {
	x224Resp := []byte{
		0x03, 0x00, 0x00, 0x13,
		0x0e, 0xd0, 0x00, 0x00, 0x12, 0x34, 0x00,
		0x02, 0x00, 0x08, 0x00, 0x02, 0x00, 0x00, 0x00,
	}
	cert1 := []byte{0x30, 0x82, 0x01, 0x01, 0xAA, 0xBB}
	cert2 := []byte{0x30, 0x82, 0x01, 0x02, 0xCC, 0xDD}

	orig := NewResponsePdu("127.0.0.1:3389", x224Resp, [][]byte{cert1, cert2})
	derBytes, err := orig.MarshalDER()
	if err != nil {
		t.Fatalf("MarshalDER failed: %v", err)
	}

	decoded, err := UnmarshalRDCleanPathPdu(derBytes)
	if err != nil {
		t.Fatalf("UnmarshalRDCleanPathPdu failed: %v", err)
	}
	if decoded.Version != Version1 {
		t.Fatalf("version: got %d, want %d", decoded.Version, Version1)
	}
	if decoded.ServerAddr != "127.0.0.1:3389" {
		t.Fatalf("serverAddr: got %q, want %q", decoded.ServerAddr, "127.0.0.1:3389")
	}
	if !bytes.Equal(decoded.X224ConnectionPdu, x224Resp) {
		t.Fatalf("x224 mismatch")
	}
	if len(decoded.ServerCertChain) != 2 || !bytes.Equal(decoded.ServerCertChain[0], cert1) || !bytes.Equal(decoded.ServerCertChain[1], cert2) {
		t.Fatalf("cert chain mismatch: got %d certs", len(decoded.ServerCertChain))
	}
}

func TestRDCleanPathPduRoundTrip_Error(t *testing.T) {
	httpStatus := uint16(401)
	wsa := uint16(10061)
	tlsAlert := uint8(0) // close_notify = 0, verify zero value is preserved when pointer is non-nil

	orig := NewErrorPdu(ErrCodeExpired, &httpStatus, &wsa, &tlsAlert)
	derBytes, err := orig.MarshalDER()
	if err != nil {
		t.Fatalf("MarshalDER failed: %v", err)
	}

	decoded, err := UnmarshalRDCleanPathPdu(derBytes)
	if err != nil {
		t.Fatalf("UnmarshalRDCleanPathPdu failed: %v", err)
	}
	if decoded.Error == nil {
		t.Fatalf("expected non-nil Error")
	}
	if decoded.Error.ErrorCode != ErrCodeExpired {
		t.Fatalf("ErrorCode: got %d, want %d", decoded.Error.ErrorCode, ErrCodeExpired)
	}
	if decoded.Error.HTTPStatusCode == nil || *decoded.Error.HTTPStatusCode != 401 {
		t.Fatalf("HTTPStatusCode mismatch: %v", decoded.Error.HTTPStatusCode)
	}
	if decoded.Error.WSALastError == nil || *decoded.Error.WSALastError != 10061 {
		t.Fatalf("WSALastError mismatch: %v", decoded.Error.WSALastError)
	}
	if decoded.Error.TLSAlertCode == nil || *decoded.Error.TLSAlertCode != 0 {
		t.Fatalf("TLSAlertCode mismatch: %v", decoded.Error.TLSAlertCode)
	}
}

func TestUnmarshalRDCleanPathPdu_RejectsInvalid(t *testing.T) {
	if _, err := UnmarshalRDCleanPathPdu([]byte{0x05, 0x00}); err == nil {
		t.Fatalf("expected error for non-SEQUENCE input")
	}
	// Empty SEQUENCE (missing version [0])
	if _, err := UnmarshalRDCleanPathPdu([]byte{0x30, 0x00}); err == nil {
		t.Fatalf("expected error for missing version")
	}
}

// generateSelfSignedCert creates an ephemeral ECDSA TLS certificate for mock RDP server tests.
func generateSelfSignedCert(t *testing.T) (tls.Certificate, []byte) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "mock-rdp-server"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	derBytes, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatalf("create cert: %v", err)
	}
	return tls.Certificate{
		Certificate: [][]byte{derBytes},
		PrivateKey:  priv,
	}, derBytes
}

func makeX224ConnConfirm(negType byte) []byte {
	pkt := make([]byte, 19)
	pkt[0] = 0x03 // TPKT v3
	pkt[1] = 0x00
	binary.BigEndian.PutUint16(pkt[2:4], 19)
	pkt[4] = 0x0e // X.224 LI
	pkt[5] = 0xd0 // X.224 Connection Confirm
	pkt[11] = negType
	pkt[13] = 0x08
	pkt[15] = 0x02 // PROTOCOL_HYBRID
	return pkt
}

func TestServeRDCleanPath_FullHandshakeAndRelay(t *testing.T) {
	tlsCert, certDER := generateSelfSignedCert(t)
	wantX224Req := []byte{
		0x03, 0x00, 0x00, 0x13,
		0x0e, 0xe0, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x01, 0x00, 0x08, 0x00, 0x03, 0x00, 0x00, 0x00,
	}
	wantX224Resp := makeX224ConnConfirm(0x02) // TYPE_RDP_NEG_RSP

	// Start mock RDP server (plain TCP -> X.224 -> TLS upgrade -> echo relay).
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen mock RDP server: %v", err)
	}
	defer ln.Close()

	serverErrCh := make(chan error, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			serverErrCh <- err
			return
		}
		defer conn.Close()

		// 1. Read X.224 Connection Request
		gotReq, err := readTPKTPacket(conn)
		if err != nil {
			serverErrCh <- err
			return
		}
		if !bytes.Equal(gotReq, wantX224Req) {
			serverErrCh <- io.ErrUnexpectedEOF
			return
		}

		// 2. Write X.224 Connection Confirm
		if _, err := conn.Write(wantX224Resp); err != nil {
			serverErrCh <- err
			return
		}

		// 3. Upgrade to TLS
		tlsConn := tls.Server(conn, &tls.Config{
			Certificates: []tls.Certificate{tlsCert},
		})
		if err := tlsConn.Handshake(); err != nil {
			serverErrCh <- err
			return
		}
		defer tlsConn.Close()

		// 4. Bidirectional echo over TLS
		_, _ = io.Copy(tlsConn, tlsConn)
		serverErrCh <- nil
	}()

	// Start WebSocket proxy server bound strictly to ln.Addr().String().
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	proxyErrCh := make(chan error, 1)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			proxyErrCh <- err
			return
		}
		defer ws.Close()
		proxyErrCh <- ServeRDCleanPath(r.Context(), ws, ProxyConfig{
			TargetAddr: ln.Addr().String(),
			ValidateProxyAuth: func(tok string) error {
				if tok != "valid-one-time-token" {
					return &ProxyAuthError{Code: ErrCodeExpired, HTTPStatus: 401, Message: "invalid token"}
				}
				return nil
			},
		})
	}))
	defer ts.Close()

	// Connect WebSocket client.
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")
	ws, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial ws proxy: %v", err)
	}
	defer ws.Close()

	// Send RDCleanPath request with a BOGUS destination to verify SSRF protection
	// (proxy must ignore Destination and dial ln.Addr() instead).
	reqPdu := &RDCleanPathPdu{
		Version:           Version1,
		Destination:       "evil.invalid:9999",
		ProxyAuth:         "valid-one-time-token",
		X224ConnectionPdu: wantX224Req,
	}
	reqDER, err := reqPdu.MarshalDER()
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	if err := ws.WriteMessage(websocket.BinaryMessage, reqDER); err != nil {
		t.Fatalf("write request: %v", err)
	}

	// Read RDCleanPath response PDU.
	msgType, respBytes, err := ws.ReadMessage()
	if err != nil {
		t.Fatalf("read response PDU: %v", err)
	}
	if msgType != websocket.BinaryMessage {
		t.Fatalf("expected binary message, got %d", msgType)
	}
	respPdu, err := UnmarshalRDCleanPathPdu(respBytes)
	if err != nil {
		t.Fatalf("unmarshal response PDU: %v", err)
	}
	if respPdu.Error != nil {
		t.Fatalf("unexpected error PDU: %+v", respPdu.Error)
	}
	if respPdu.Version != Version1 {
		t.Fatalf("response version: got %d, want %d", respPdu.Version, Version1)
	}
	if respPdu.ServerAddr != ln.Addr().String() {
		t.Fatalf("serverAddr: got %q, want %q", respPdu.ServerAddr, ln.Addr().String())
	}
	if !bytes.Equal(respPdu.X224ConnectionPdu, wantX224Resp) {
		t.Fatalf("x224 response mismatch")
	}
	if len(respPdu.ServerCertChain) != 1 || !bytes.Equal(respPdu.ServerCertChain[0], certDER) {
		t.Fatalf("server cert chain mismatch: got %d certs", len(respPdu.ServerCertChain))
	}

	// Verify bidirectional TLS data relay through the WebSocket tunnel.
	testPayload := []byte("hello-ironrdp-over-tls-stream")
	if err := ws.WriteMessage(websocket.BinaryMessage, testPayload); err != nil {
		t.Fatalf("write relay payload: %v", err)
	}
	msgType, echoed, err := ws.ReadMessage()
	if err != nil {
		t.Fatalf("read echoed payload: %v", err)
	}
	if msgType != websocket.BinaryMessage || !bytes.Equal(echoed, testPayload) {
		t.Fatalf("echo mismatch: type=%d payload=%q", msgType, string(echoed))
	}

	// Clean teardown.
	_ = ws.Close()
	select {
	case err := <-proxyErrCh:
		if err != nil {
			t.Fatalf("proxy returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for proxy teardown")
	}
	select {
	case err := <-serverErrCh:
		if err != nil {
			t.Fatalf("mock RDP server error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for mock RDP server teardown")
	}
}

func TestServeRDCleanPath_RejectsInvalidProxyAuth(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		_ = ServeRDCleanPath(context.Background(), ws, ProxyConfig{
			TargetAddr: "127.0.0.1:1",
			ValidateProxyAuth: func(tok string) error {
				return &ProxyAuthError{Code: ErrCodeExpired, HTTPStatus: 401, Message: "expired"}
			},
		})
	}))
	defer ts.Close()

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")
	ws, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer ws.Close()

	reqDER, _ := (&RDCleanPathPdu{
		Version:           Version1,
		ProxyAuth:         "bad-token",
		X224ConnectionPdu: []byte{0x03, 0x00, 0x00, 0x04},
	}).MarshalDER()
	if err := ws.WriteMessage(websocket.BinaryMessage, reqDER); err != nil {
		t.Fatalf("write: %v", err)
	}

	_, respBytes, err := ws.ReadMessage()
	if err != nil {
		t.Fatalf("read error PDU: %v", err)
	}
	resp, err := UnmarshalRDCleanPathPdu(respBytes)
	if err != nil {
		t.Fatalf("unmarshal error PDU: %v", err)
	}
	if resp.Error == nil || resp.Error.ErrorCode != ErrCodeExpired {
		t.Fatalf("expected ErrCodeExpired (100), got %+v", resp.Error)
	}
	if resp.Error.HTTPStatusCode == nil || *resp.Error.HTTPStatusCode != 401 {
		t.Fatalf("expected HTTP 401, got %+v", resp.Error.HTTPStatusCode)
	}
}

func TestServeRDCleanPath_NegotiationFailure(t *testing.T) {
	negFail := makeX224ConnConfirm(0x03) // TYPE_RDP_NEG_FAILURE

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = readTPKTPacket(conn)
		_, _ = conn.Write(negFail)
	}()

	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		_ = ServeRDCleanPath(r.Context(), ws, ProxyConfig{
			TargetAddr: ln.Addr().String(),
		})
	}))
	defer ts.Close()

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")
	ws, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer ws.Close()

	reqDER, _ := (&RDCleanPathPdu{
		Version:           Version1,
		X224ConnectionPdu: []byte{0x03, 0x00, 0x00, 0x0b, 0x06, 0xe0, 0x00, 0x00, 0x00, 0x00, 0x00},
	}).MarshalDER()
	_ = ws.WriteMessage(websocket.BinaryMessage, reqDER)

	_, respBytes, err := ws.ReadMessage()
	if err != nil {
		t.Fatalf("read error PDU: %v", err)
	}
	resp, err := UnmarshalRDCleanPathPdu(respBytes)
	if err != nil {
		t.Fatalf("unmarshal error PDU: %v", err)
	}
	if resp.Error == nil || resp.Error.ErrorCode != ErrCodeNegotiation {
		t.Fatalf("expected ErrCodeNegotiation (2), got %+v", resp.Error)
	}
	if !bytes.Equal(resp.X224ConnectionPdu, negFail) {
		t.Fatalf("expected server X.224 negotiation failure bytes to be forwarded")
	}
}
