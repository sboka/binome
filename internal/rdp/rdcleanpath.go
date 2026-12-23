package rdp

import (
	"encoding/asn1"
	"fmt"
	"math"
)

// RDCleanPath protocol version constants matching IronRDP's ironrdp-rdcleanpath crate.
const (
	BaseVersion int64 = 3389
	Version1    int64 = BaseVersion + 1 // 3390
)

// Standard RDCleanPath error codes (matching ironrdp-rdcleanpath).
const (
	ErrCodeGeneral             uint16 = 1
	ErrCodeNegotiation         uint16 = 2
	ErrCodeExpired             uint16 = 100
	ErrCodeNotYetValid         uint16 = 101
	ErrCodeRevoked             uint16 = 102
	ErrCodeTargetUnreachable   uint16 = 103
	ErrCodeDNSResolutionFailed uint16 = 104
	ErrCodeTLSHandshakeFailed  uint16 = 105
)

// RDCleanPathErr represents the ASN.1 DER error structure carried in an RDCleanPathPdu.
//
//	RDCleanPathErr ::= SEQUENCE {
//	    errorCode      [0] EXPLICIT INTEGER,
//	    httpStatusCode [1] EXPLICIT INTEGER OPTIONAL,
//	    wsaLastError   [2] EXPLICIT INTEGER OPTIONAL,
//	    tlsAlertCode   [3] EXPLICIT INTEGER OPTIONAL
//	}
type RDCleanPathErr struct {
	ErrorCode      uint16
	HTTPStatusCode *uint16
	WSALastError   *uint16
	TLSAlertCode   *uint8
}

// RDCleanPathPdu represents the ASN.1 DER PDU exchanged between an IronRDP client
// and an RDCleanPath WebSocket proxy.
//
//	RDCleanPathPdu ::= SEQUENCE {
//	    version           [0] EXPLICIT INTEGER,
//	    error             [1] EXPLICIT RDCleanPathErr OPTIONAL,
//	    destination       [2] EXPLICIT UTF8String OPTIONAL,
//	    proxyAuth         [3] EXPLICIT UTF8String OPTIONAL,
//	    serverAuth        [4] EXPLICIT UTF8String OPTIONAL,
//	    preconnectionBlob [5] EXPLICIT UTF8String OPTIONAL,
//	    x224ConnectionPdu [6] EXPLICIT OCTET STRING OPTIONAL,
//	    serverCertChain   [7] EXPLICIT SEQUENCE OF OCTET STRING OPTIONAL,
//	    -- [8] ocspResponse (reserved / omitted)
//	    serverAddr        [9] EXPLICIT UTF8String OPTIONAL
//	}
type RDCleanPathPdu struct {
	Version           int64
	Error             *RDCleanPathErr
	Destination       string
	ProxyAuth         string
	ServerAuth        string
	PreconnectionBlob string
	X224ConnectionPdu []byte
	ServerCertChain   [][]byte
	ServerAddr        string
}

// NewErrorPdu constructs a Version1 RDCleanPath error PDU.
func NewErrorPdu(code uint16, httpStatus *uint16, wsaErr *uint16, tlsAlert *uint8) *RDCleanPathPdu {
	return &RDCleanPathPdu{
		Version: Version1,
		Error: &RDCleanPathErr{
			ErrorCode:      code,
			HTTPStatusCode: httpStatus,
			WSALastError:   wsaErr,
			TLSAlertCode:   tlsAlert,
		},
	}
}

// NewResponsePdu constructs a Version1 RDCleanPath response PDU.
func NewResponsePdu(serverAddr string, x224Resp []byte, certChain [][]byte) *RDCleanPathPdu {
	return &RDCleanPathPdu{
		Version:           Version1,
		X224ConnectionPdu: x224Resp,
		ServerCertChain:   certChain,
		ServerAddr:        serverAddr,
	}
}

// MarshalDER encodes the RDCleanPathPdu into ASN.1 DER bytes strictly matching
// IronRDP's der::Sequence EXPLICIT context-specific tagging and UTF8String types.
func (p *RDCleanPathPdu) MarshalDER() ([]byte, error) {
	if p == nil {
		return nil, fmt.Errorf("rdcleanpath: cannot marshal nil PDU")
	}
	var fields []asn1.RawValue

	// [0] EXPLICIT INTEGER (version)
	verField, err := marshalExplicitField(0, p.Version)
	if err != nil {
		return nil, fmt.Errorf("rdcleanpath: marshal version: %w", err)
	}
	fields = append(fields, verField)

	// [1] EXPLICIT RDCleanPathErr OPTIONAL
	if p.Error != nil {
		errDER, err := p.Error.marshalDER()
		if err != nil {
			return nil, fmt.Errorf("rdcleanpath: marshal error: %w", err)
		}
		fields = append(fields, asn1.RawValue{
			Class:      asn1.ClassContextSpecific,
			Tag:        1,
			IsCompound: true,
			Bytes:      errDER,
		})
	}

	// [2] EXPLICIT UTF8String OPTIONAL (destination)
	if p.Destination != "" {
		f, err := marshalExplicitUTF8String(2, p.Destination)
		if err != nil {
			return nil, fmt.Errorf("rdcleanpath: marshal destination: %w", err)
		}
		fields = append(fields, f)
	}

	// [3] EXPLICIT UTF8String OPTIONAL (proxy_auth)
	if p.ProxyAuth != "" {
		f, err := marshalExplicitUTF8String(3, p.ProxyAuth)
		if err != nil {
			return nil, fmt.Errorf("rdcleanpath: marshal proxy_auth: %w", err)
		}
		fields = append(fields, f)
	}

	// [4] EXPLICIT UTF8String OPTIONAL (server_auth)
	if p.ServerAuth != "" {
		f, err := marshalExplicitUTF8String(4, p.ServerAuth)
		if err != nil {
			return nil, fmt.Errorf("rdcleanpath: marshal server_auth: %w", err)
		}
		fields = append(fields, f)
	}

	// [5] EXPLICIT UTF8String OPTIONAL (preconnection_blob)
	if p.PreconnectionBlob != "" {
		f, err := marshalExplicitUTF8String(5, p.PreconnectionBlob)
		if err != nil {
			return nil, fmt.Errorf("rdcleanpath: marshal preconnection_blob: %w", err)
		}
		fields = append(fields, f)
	}

	// [6] EXPLICIT OCTET STRING OPTIONAL (x224_connection_pdu)
	if len(p.X224ConnectionPdu) > 0 {
		f, err := marshalExplicitField(6, p.X224ConnectionPdu)
		if err != nil {
			return nil, fmt.Errorf("rdcleanpath: marshal x224_connection_pdu: %w", err)
		}
		fields = append(fields, f)
	}

	// [7] EXPLICIT SEQUENCE OF OCTET STRING OPTIONAL (server_cert_chain)
	if len(p.ServerCertChain) > 0 {
		f, err := marshalExplicitField(7, p.ServerCertChain)
		if err != nil {
			return nil, fmt.Errorf("rdcleanpath: marshal server_cert_chain: %w", err)
		}
		fields = append(fields, f)
	}

	// [9] EXPLICIT UTF8String OPTIONAL (server_addr)
	if p.ServerAddr != "" {
		f, err := marshalExplicitUTF8String(9, p.ServerAddr)
		if err != nil {
			return nil, fmt.Errorf("rdcleanpath: marshal server_addr: %w", err)
		}
		fields = append(fields, f)
	}

	return marshalSequence(fields)
}

func (e *RDCleanPathErr) marshalDER() ([]byte, error) {
	var fields []asn1.RawValue

	// [0] EXPLICIT INTEGER (error_code)
	codeField, err := marshalExplicitField(0, int(e.ErrorCode))
	if err != nil {
		return nil, err
	}
	fields = append(fields, codeField)

	// [1] EXPLICIT INTEGER OPTIONAL (http_status_code)
	if e.HTTPStatusCode != nil {
		f, err := marshalExplicitField(1, int(*e.HTTPStatusCode))
		if err != nil {
			return nil, err
		}
		fields = append(fields, f)
	}

	// [2] EXPLICIT INTEGER OPTIONAL (wsa_last_error)
	if e.WSALastError != nil {
		f, err := marshalExplicitField(2, int(*e.WSALastError))
		if err != nil {
			return nil, err
		}
		fields = append(fields, f)
	}

	// [3] EXPLICIT INTEGER OPTIONAL (tls_alert_code)
	if e.TLSAlertCode != nil {
		f, err := marshalExplicitField(3, int(*e.TLSAlertCode))
		if err != nil {
			return nil, err
		}
		fields = append(fields, f)
	}

	return marshalSequence(fields)
}

// UnmarshalRDCleanPathPdu decodes an ASN.1 DER-encoded RDCleanPathPdu.
func UnmarshalRDCleanPathPdu(data []byte) (*RDCleanPathPdu, error) {
	var seq asn1.RawValue
	rest, err := asn1.Unmarshal(data, &seq)
	if err != nil {
		return nil, fmt.Errorf("rdcleanpath: unmarshal sequence: %w", err)
	}
	if len(rest) > 0 {
		return nil, fmt.Errorf("rdcleanpath: trailing bytes (%d) after PDU", len(rest))
	}
	if seq.Class != asn1.ClassUniversal || seq.Tag != asn1.TagSequence || !seq.IsCompound {
		return nil, fmt.Errorf("rdcleanpath: expected ASN.1 SEQUENCE, got class=%d tag=%d compound=%v", seq.Class, seq.Tag, seq.IsCompound)
	}

	pdu := &RDCleanPathPdu{}
	hasVersion := false
	lastTag := -1
	inner := seq.Bytes

	for len(inner) > 0 {
		var field asn1.RawValue
		inner, err = asn1.Unmarshal(inner, &field)
		if err != nil {
			return nil, fmt.Errorf("rdcleanpath: unmarshal field: %w", err)
		}
		if field.Class != asn1.ClassContextSpecific || !field.IsCompound {
			return nil, fmt.Errorf("rdcleanpath: expected EXPLICIT context-specific tag, got class=%d tag=%d compound=%v", field.Class, field.Tag, field.IsCompound)
		}
		if field.Tag <= lastTag {
			return nil, fmt.Errorf("rdcleanpath: out-of-order or duplicate tag [%d] after [%d]", field.Tag, lastTag)
		}
		lastTag = field.Tag

		switch field.Tag {
		case 0: // version
			var ver int64
			if err := unmarshalExact(field.Bytes, &ver); err != nil {
				return nil, fmt.Errorf("rdcleanpath: decode version: %w", err)
			}
			pdu.Version = ver
			hasVersion = true
		case 1: // error
			errVal, err := unmarshalRDCleanPathErr(field.Bytes)
			if err != nil {
				return nil, fmt.Errorf("rdcleanpath: decode error: %w", err)
			}
			pdu.Error = errVal
		case 2: // destination
			s, err := unmarshalString(field.Bytes)
			if err != nil {
				return nil, fmt.Errorf("rdcleanpath: decode destination: %w", err)
			}
			pdu.Destination = s
		case 3: // proxy_auth
			s, err := unmarshalString(field.Bytes)
			if err != nil {
				return nil, fmt.Errorf("rdcleanpath: decode proxy_auth: %w", err)
			}
			pdu.ProxyAuth = s
		case 4: // server_auth
			s, err := unmarshalString(field.Bytes)
			if err != nil {
				return nil, fmt.Errorf("rdcleanpath: decode server_auth: %w", err)
			}
			pdu.ServerAuth = s
		case 5: // preconnection_blob
			s, err := unmarshalString(field.Bytes)
			if err != nil {
				return nil, fmt.Errorf("rdcleanpath: decode preconnection_blob: %w", err)
			}
			pdu.PreconnectionBlob = s
		case 6: // x224_connection_pdu
			var b []byte
			if err := unmarshalExact(field.Bytes, &b); err != nil {
				return nil, fmt.Errorf("rdcleanpath: decode x224_connection_pdu: %w", err)
			}
			pdu.X224ConnectionPdu = b
		case 7: // server_cert_chain
			var chain [][]byte
			if err := unmarshalExact(field.Bytes, &chain); err != nil {
				return nil, fmt.Errorf("rdcleanpath: decode server_cert_chain: %w", err)
			}
			pdu.ServerCertChain = chain
		case 9: // server_addr
			s, err := unmarshalString(field.Bytes)
			if err != nil {
				return nil, fmt.Errorf("rdcleanpath: decode server_addr: %w", err)
			}
			pdu.ServerAddr = s
		default:
			return nil, fmt.Errorf("rdcleanpath: unknown context-specific tag [%d]", field.Tag)
		}
	}

	if !hasVersion {
		return nil, fmt.Errorf("rdcleanpath: missing required version field [0]")
	}
	return pdu, nil
}

func unmarshalRDCleanPathErr(data []byte) (*RDCleanPathErr, error) {
	var seq asn1.RawValue
	rest, err := asn1.Unmarshal(data, &seq)
	if err != nil {
		return nil, err
	}
	if len(rest) > 0 {
		return nil, fmt.Errorf("trailing bytes (%d) after RDCleanPathErr", len(rest))
	}
	if seq.Class != asn1.ClassUniversal || seq.Tag != asn1.TagSequence || !seq.IsCompound {
		return nil, fmt.Errorf("expected SEQUENCE for RDCleanPathErr")
	}

	out := &RDCleanPathErr{}
	hasCode := false
	lastTag := -1
	inner := seq.Bytes

	for len(inner) > 0 {
		var field asn1.RawValue
		inner, err = asn1.Unmarshal(inner, &field)
		if err != nil {
			return nil, err
		}
		if field.Class != asn1.ClassContextSpecific || !field.IsCompound {
			return nil, fmt.Errorf("expected EXPLICIT context-specific tag in RDCleanPathErr")
		}
		if field.Tag <= lastTag {
			return nil, fmt.Errorf("out-of-order or duplicate tag [%d] in RDCleanPathErr", field.Tag)
		}
		lastTag = field.Tag

		var v int64
		if err := unmarshalExact(field.Bytes, &v); err != nil {
			return nil, fmt.Errorf("decode error field [%d]: %w", field.Tag, err)
		}

		switch field.Tag {
		case 0:
			if v < 0 || v > math.MaxUint16 {
				return nil, fmt.Errorf("error_code out of uint16 range: %d", v)
			}
			out.ErrorCode = uint16(v)
			hasCode = true
		case 1:
			if v < 0 || v > math.MaxUint16 {
				return nil, fmt.Errorf("http_status_code out of uint16 range: %d", v)
			}
			u := uint16(v)
			out.HTTPStatusCode = &u
		case 2:
			if v < 0 || v > math.MaxUint16 {
				return nil, fmt.Errorf("wsa_last_error out of uint16 range: %d", v)
			}
			u := uint16(v)
			out.WSALastError = &u
		case 3:
			if v < 0 || v > math.MaxUint8 {
				return nil, fmt.Errorf("tls_alert_code out of uint8 range: %d", v)
			}
			u := uint8(v)
			out.TLSAlertCode = &u
		default:
			return nil, fmt.Errorf("unknown tag [%d] in RDCleanPathErr", field.Tag)
		}
	}

	if !hasCode {
		return nil, fmt.Errorf("missing required error_code [0] in RDCleanPathErr")
	}
	return out, nil
}

func marshalExplicitField(tag int, val any) (asn1.RawValue, error) {
	inner, err := asn1.Marshal(val)
	if err != nil {
		return asn1.RawValue{}, err
	}
	return asn1.RawValue{
		Class:      asn1.ClassContextSpecific,
		Tag:        tag,
		IsCompound: true,
		Bytes:      inner,
	}, nil
}

func marshalExplicitUTF8String(tag int, s string) (asn1.RawValue, error) {
	// IronRDP's Rust der crate encodes String as UTF8String (universal tag 12 = 0x0C).
	inner, err := asn1.MarshalWithParams(s, "utf8")
	if err != nil {
		return asn1.RawValue{}, err
	}
	return asn1.RawValue{
		Class:      asn1.ClassContextSpecific,
		Tag:        tag,
		IsCompound: true,
		Bytes:      inner,
	}, nil
}

func marshalSequence(fields []asn1.RawValue) ([]byte, error) {
	var body []byte
	for _, f := range fields {
		b, err := asn1.Marshal(f)
		if err != nil {
			return nil, err
		}
		body = append(body, b...)
	}
	return asn1.Marshal(asn1.RawValue{
		Class:      asn1.ClassUniversal,
		Tag:        asn1.TagSequence,
		IsCompound: true,
		Bytes:      body,
	})
}

func unmarshalExact(data []byte, dst any) error {
	rest, err := asn1.Unmarshal(data, dst)
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return fmt.Errorf("trailing bytes (%d)", len(rest))
	}
	return nil
}

func unmarshalString(data []byte) (string, error) {
	var raw asn1.RawValue
	rest, err := asn1.Unmarshal(data, &raw)
	if err != nil {
		return "", err
	}
	if len(rest) > 0 {
		return "", fmt.Errorf("trailing bytes (%d) after string", len(rest))
	}
	if raw.Class != asn1.ClassUniversal {
		return "", fmt.Errorf("expected universal string tag, got class=%d tag=%d", raw.Class, raw.Tag)
	}
	switch raw.Tag {
	case asn1.TagUTF8String, asn1.TagPrintableString, asn1.TagIA5String:
		return string(raw.Bytes), nil
	default:
		return "", fmt.Errorf("unsupported string tag %d", raw.Tag)
	}
}

func uint16Ptr(v uint16) *uint16 { return &v }
