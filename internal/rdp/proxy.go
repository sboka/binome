package rdp

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	defaultDialTimeout      = 10 * time.Second
	defaultHandshakeTimeout = 15 * time.Second
	relayBufferSize         = 32 * 1024
)

// ProxyAuthError allows callers to communicate a specific RDCleanPath error code
// and HTTP status code when proxy_auth validation fails.
type ProxyAuthError struct {
	Code       uint16
	HTTPStatus uint16
	Message    string
}

func (e *ProxyAuthError) Error() string {
	return e.Message
}

// ProxyConfig configures a single RDCleanPath WebSocket-to-RDP-TLS bridge session.
type ProxyConfig struct {
	// TargetAddr is the authoritative "host:port" of the saved RDP session.
	// The proxy ALWAYS dials TargetAddr and NEVER dials the client-supplied
	// Destination field from the RDCleanPathPdu (SSRF protection).
	TargetAddr string

	// ValidateProxyAuth optionally validates the proxy_auth token from the
	// client's RDCleanPathPdu request. Returning a *ProxyAuthError controls
	// the error_code and http_status_code sent back in the RDCleanPathErr PDU.
	ValidateProxyAuth func(proxyAuth string) error

	// DialTimeout overrides the TCP dial timeout (defaults to 10s).
	DialTimeout time.Duration

	// HandshakeTimeout overrides the RDCleanPath + X.224 + TLS handshake timeout (defaults to 15s).
	HandshakeTimeout time.Duration

	// TLSMinVersion overrides the minimum TLS version for the backend RDP connection.
	// Defaults to tls.VersionTLS12 if zero.
	TLSMinVersion uint16
}

// ServeRDCleanPath runs the RDCleanPath handshake over ws and then bridges
// binary WebSocket frames bidirectionally with the upgraded RDP TLS stream.
// It always closes the backend connection before returning; the caller remains
// responsible for closing ws (typically via defer ws.Close()).
func ServeRDCleanPath(ctx context.Context, ws *websocket.Conn, cfg ProxyConfig) error {
	if ws == nil {
		return fmt.Errorf("rdp proxy: nil websocket connection")
	}
	if cfg.TargetAddr == "" {
		sendErrorPdu(ws, ErrCodeGeneral, uint16Ptr(500), nil, nil)
		return fmt.Errorf("rdp proxy: empty target address")
	}

	dialTimeout := cfg.DialTimeout
	if dialTimeout <= 0 {
		dialTimeout = defaultDialTimeout
	}
	handshakeTimeout := cfg.HandshakeTimeout
	if handshakeTimeout <= 0 {
		handshakeTimeout = defaultHandshakeTimeout
	}

	// 1. Read the client's RDCleanPath request PDU (first binary WebSocket frame).
	_ = ws.SetReadDeadline(time.Now().Add(handshakeTimeout))
	msgType, payload, err := ws.ReadMessage()
	if err != nil {
		return fmt.Errorf("rdp proxy: read request PDU: %w", err)
	}
	if msgType != websocket.BinaryMessage {
		sendErrorPdu(ws, ErrCodeGeneral, uint16Ptr(400), nil, nil)
		return fmt.Errorf("rdp proxy: expected binary WebSocket message, got type %d", msgType)
	}

	reqPdu, err := UnmarshalRDCleanPathPdu(payload)
	if err != nil {
		sendErrorPdu(ws, ErrCodeGeneral, uint16Ptr(400), nil, nil)
		return fmt.Errorf("rdp proxy: decode request PDU: %w", err)
	}

	if reqPdu.Version != Version1 {
		sendErrorPdu(ws, ErrCodeGeneral, uint16Ptr(400), nil, nil)
		return fmt.Errorf("rdp proxy: unsupported RDCleanPath version %d (expected %d)", reqPdu.Version, Version1)
	}

	// 2. Validate proxy_auth token if configured.
	if cfg.ValidateProxyAuth != nil {
		if err := cfg.ValidateProxyAuth(reqPdu.ProxyAuth); err != nil {
			var authErr *ProxyAuthError
			if errors.As(err, &authErr) {
				code := authErr.Code
				if code == 0 {
					code = ErrCodeGeneral
				}
				var httpStatus *uint16
				if authErr.HTTPStatus != 0 {
					httpStatus = uint16Ptr(authErr.HTTPStatus)
				}
				sendErrorPdu(ws, code, httpStatus, nil, nil)
			} else {
				sendErrorPdu(ws, ErrCodeGeneral, uint16Ptr(401), nil, nil)
			}
			return fmt.Errorf("rdp proxy: proxy auth rejected: %w", err)
		}
	}

	if len(reqPdu.X224ConnectionPdu) == 0 {
		sendErrorPdu(ws, ErrCodeGeneral, uint16Ptr(400), nil, nil)
		return fmt.Errorf("rdp proxy: missing x224_connection_pdu in request")
	}

	// 3. Strictly dial the saved session's TargetAddr (never reqPdu.Destination).
	dialer := &net.Dialer{Timeout: dialTimeout}
	tcpConn, err := dialer.DialContext(ctx, "tcp", cfg.TargetAddr)
	if err != nil {
		var dnsErr *net.DNSError
		if errors.As(err, &dnsErr) {
			sendErrorPdu(ws, ErrCodeDNSResolutionFailed, nil, nil, nil)
		} else {
			sendErrorPdu(ws, ErrCodeTargetUnreachable, nil, nil, nil)
		}
		return fmt.Errorf("rdp proxy: dial target %s: %w", cfg.TargetAddr, err)
	}
	defer tcpConn.Close()

	// 4. Perform X.224 Connection Request / Confirm exchange over TCP.
	_ = tcpConn.SetDeadline(time.Now().Add(handshakeTimeout))

	if reqPdu.PreconnectionBlob != "" {
		if _, err := tcpConn.Write([]byte(reqPdu.PreconnectionBlob)); err != nil {
			sendErrorPdu(ws, ErrCodeTargetUnreachable, nil, nil, nil)
			return fmt.Errorf("rdp proxy: write preconnection blob: %w", err)
		}
	}

	if _, err := tcpConn.Write(reqPdu.X224ConnectionPdu); err != nil {
		sendErrorPdu(ws, ErrCodeTargetUnreachable, nil, nil, nil)
		return fmt.Errorf("rdp proxy: write X.224 connection request: %w", err)
	}

	x224Resp, err := readTPKTPacket(tcpConn)
	if err != nil {
		sendErrorPdu(ws, ErrCodeTargetUnreachable, nil, nil, nil)
		return fmt.Errorf("rdp proxy: read X.224 connection confirm: %w", err)
	}

	// If the RDP server responded with an RDP_NEG_FAILURE structure inside X.224 CC,
	// return a Negotiation Error PDU carrying the server's X.224 response so IronRDP
	// can report the exact negotiation failure reason (e.g. CredSSP required).
	if isRDPNegotiationFailure(x224Resp) {
		negErrPdu := &RDCleanPathPdu{
			Version: Version1,
			Error: &RDCleanPathErr{
				ErrorCode: ErrCodeNegotiation,
			},
			X224ConnectionPdu: x224Resp,
		}
		if derBytes, merr := negErrPdu.MarshalDER(); merr == nil {
			_ = ws.WriteMessage(websocket.BinaryMessage, derBytes)
		}
		return fmt.Errorf("rdp proxy: server returned RDP negotiation failure")
	}

	// 5. Upgrade TCP connection to TLS.
	// RDP servers commonly present self-signed certificates; IronRDP receives
	// the full peer certificate chain in ServerCertChain for CredSSP/NLA binding.
	host, _, _ := net.SplitHostPort(cfg.TargetAddr)
	minVer := cfg.TLSMinVersion
	if minVer == 0 {
		minVer = tls.VersionTLS12
	}
	tlsCfg := &tls.Config{
		InsecureSkipVerify: true, //nolint:gosec // RDP servers use self-signed certs; cert chain forwarded to IronRDP
		ServerName:         host,
		MinVersion:         minVer,
	}
	tlsConn := tls.Client(tcpConn, tlsCfg)
	defer tlsConn.Close()

	hsCtx, cancelHS := context.WithTimeout(ctx, handshakeTimeout)
	defer cancelHS()
	if err := tlsConn.HandshakeContext(hsCtx); err != nil {
		sendErrorPdu(ws, ErrCodeTLSHandshakeFailed, nil, nil, nil)
		return fmt.Errorf("rdp proxy: TLS handshake with %s failed: %w", cfg.TargetAddr, err)
	}

	// Clear handshake deadlines before entering steady-state relay.
	_ = tcpConn.SetDeadline(time.Time{})
	_ = ws.SetReadDeadline(time.Time{})

	// 6. Extract peer certificate chain DER bytes and send RDCleanPath response PDU.
	peerCerts := tlsConn.ConnectionState().PeerCertificates
	certChain := make([][]byte, 0, len(peerCerts))
	for _, cert := range peerCerts {
		certChain = append(certChain, cert.Raw)
	}

	respPdu := NewResponsePdu(tcpConn.RemoteAddr().String(), x224Resp, certChain)
	respDER, err := respPdu.MarshalDER()
	if err != nil {
		sendErrorPdu(ws, ErrCodeGeneral, uint16Ptr(500), nil, nil)
		return fmt.Errorf("rdp proxy: marshal response PDU: %w", err)
	}
	if err := ws.WriteMessage(websocket.BinaryMessage, respDER); err != nil {
		return fmt.Errorf("rdp proxy: write response PDU: %w", err)
	}

	// 7. Bridge binary WebSocket frames <-> TLS stream bidirectionally until close.
	return bridgeWebSocketAndTLS(ctx, ws, tlsConn)
}

// readTPKTPacket reads a single TPKT-framed packet (RFC 1006: 4-byte header + payload).
func readTPKTPacket(r io.Reader) ([]byte, error) {
	var header [4]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return nil, fmt.Errorf("read TPKT header: %w", err)
	}
	if header[0] != 0x03 {
		return nil, fmt.Errorf("invalid TPKT version 0x%02x (expected 0x03)", header[0])
	}
	totalLen := int(binary.BigEndian.Uint16(header[2:4]))
	if totalLen < 4 {
		return nil, fmt.Errorf("invalid TPKT length %d", totalLen)
	}
	buf := make([]byte, totalLen)
	copy(buf[:4], header[:])
	if totalLen > 4 {
		if _, err := io.ReadFull(r, buf[4:]); err != nil {
			return nil, fmt.Errorf("read TPKT payload (%d bytes): %w", totalLen-4, err)
		}
	}
	return buf, nil
}

// isRDPNegotiationFailure inspects an X.224 Connection Confirm TPKT packet for
// an RDP_NEG_FAILURE structure (MS-RDPBCGR 2.2.1.2.2: type == 0x03).
func isRDPNegotiationFailure(tpkt []byte) bool {
	// TPKT header (4) + X.224 CC fixed header (7) + RDP_NEG_FAILURE (8) = 19 bytes.
	// X.224 CC TPDU code is 0xD0 at byte 5.
	if len(tpkt) < 19 {
		return false
	}
	if tpkt[5] != 0xD0 {
		return false
	}
	return tpkt[11] == 0x03
}

func sendErrorPdu(ws *websocket.Conn, code uint16, httpStatus *uint16, wsaErr *uint16, tlsAlert *uint8) {
	pdu := NewErrorPdu(code, httpStatus, wsaErr, tlsAlert)
	derBytes, err := pdu.MarshalDER()
	if err != nil {
		return
	}
	_ = ws.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_ = ws.WriteMessage(websocket.BinaryMessage, derBytes)
}

func bridgeWebSocketAndTLS(ctx context.Context, ws *websocket.Conn, tlsConn *tls.Conn) error {
	var closeOnce sync.Once
	closeBoth := func() {
		closeOnce.Do(func() {
			_ = tlsConn.Close()
			_ = ws.Close()
		})
	}

	// Tear down on context cancellation (e.g. server shutdown).
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			closeBoth()
		case <-done:
		}
	}()
	defer close(done)

	var wg sync.WaitGroup
	wg.Add(2)

	// TLS -> WebSocket
	go func() {
		defer wg.Done()
		defer closeBoth()
		buf := make([]byte, relayBufferSize)
		for {
			n, err := tlsConn.Read(buf)
			if n > 0 {
				if werr := ws.WriteMessage(websocket.BinaryMessage, buf[:n]); werr != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()

	// WebSocket -> TLS
	go func() {
		defer wg.Done()
		defer closeBoth()
		for {
			msgType, payload, err := ws.ReadMessage()
			if err != nil {
				return
			}
			if msgType != websocket.BinaryMessage || len(payload) == 0 {
				continue
			}
			if _, werr := tlsConn.Write(payload); werr != nil {
				return
			}
		}
	}()

	wg.Wait()
	return nil
}
