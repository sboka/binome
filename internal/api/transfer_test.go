package api

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"binome/internal/model"
	pkg_sftp "github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

func startMockAPISSHSFTPServer(t *testing.T) (int, string, func()) {
	t.Helper()
	remoteRoot := t.TempDir()

	_, privKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("failed to generate host key: %v", err)
	}
	signer, err := ssh.NewSignerFromKey(privKey)
	if err != nil {
		t.Fatalf("failed to create signer: %v", err)
	}

	sshCfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if string(pass) != "" {
				return nil, nil
			}
			return nil, fmt.Errorf("unauthorized")
		},
	}
	sshCfg.AddHostKey(signer)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen: %v", err)
	}

	go func() {
		for {
			tcpConn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, chans, reqs, err := ssh.NewServerConn(c, sshCfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for newChan := range chans {
					if newChan.ChannelType() != "session" {
						_ = newChan.Reject(ssh.UnknownChannelType, "unknown channel")
						continue
					}
					ch, requests, err := newChan.Accept()
					if err != nil {
						continue
					}
					go func(in <-chan *ssh.Request) {
						for req := range in {
							if req.Type == "subsystem" && len(req.Payload) >= 4 && string(req.Payload[4:]) == "sftp" {
								_ = req.Reply(true, nil)
								sftpSrv, sErr := pkg_sftp.NewServer(ch)
								if sErr != nil {
									_ = ch.Close()
									return
								}
								_ = sftpSrv.Serve()
								_ = sftpSrv.Close()
								_ = ch.Close()
								return
							}
							if req.WantReply {
								_ = req.Reply(false, nil)
							}
						}
					}(requests)
				}
			}(tcpConn)
		}
	}()

	port := ln.Addr().(*net.TCPAddr).Port
	return port, filepath.ToSlash(remoteRoot), func() { _ = ln.Close() }
}

func TestStatelessSSHSFTPUploadDownloadHTTP(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	port, remoteRoot, stopSSH := startMockAPISSHSFTPServer(t)
	defer stopSSH()

	sess := &model.Session{
		ID:       "api-sftp-1",
		Name:     "api-sftp-box",
		Protocol: model.ProtocolSSH,
		Host:     "127.0.0.1",
		Port:     port,
		Username: "tester",
		AuthType: model.AuthTypePassword,
		Password: "secret",
	}
	if err := srv.db.SaveSession(sess); err != nil {
		t.Fatalf("save session: %v", err)
	}

	// Start real httptest.Server so HTTP trailers are verified end-to-end.
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. Raw binary upload via POST /api/ssh/sftp/upload
	rawPayload := bytes.Repeat([]byte{0x00, 0xaa, 0x55, 0xff}, 8192)
	rawSum := sha256.Sum256(rawPayload)
	rawHash := hex.EncodeToString(rawSum[:])
	remotePath := remoteRoot + "/http/raw.bin"

	uploadURL := fmt.Sprintf("%s/api/ssh/sftp/upload?host_or_id=api-sftp-box&remote_path=%s&mode=0644",
		ts.URL, url.QueryEscape(remotePath))
	resp, err := http.Post(uploadURL, "application/octet-stream", bytes.NewReader(rawPayload))
	if err != nil {
		t.Fatalf("raw upload request failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK for raw upload, got %d: %s", resp.StatusCode, string(body))
	}
	var upOut map[string]interface{}
	if err := json.Unmarshal(body, &upOut); err != nil {
		t.Fatalf("decode upload response: %v", err)
	}
	if upOut["sha256"] != rawHash || int(upOut["bytes_transferred"].(float64)) != len(rawPayload) {
		t.Fatalf("unexpected raw upload response: %+v", upOut)
	}

	// 2. Second upload without overwrite returns 409 Conflict
	respConflict, err := http.Post(uploadURL, "application/octet-stream", bytes.NewReader([]byte("dup")))
	if err != nil {
		t.Fatalf("conflict upload request failed: %v", err)
	}
	_ = respConflict.Body.Close()
	if respConflict.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 Conflict when overwrite=false, got %d", respConflict.StatusCode)
	}

	// 3. Multipart upload with overwrite=true & backup=true replaces file and writes .bak
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	_ = mw.WriteField("host_or_id", "api-sftp-box")
	_ = mw.WriteField("remote_path", remotePath)
	_ = mw.WriteField("overwrite", "true")
	_ = mw.WriteField("backup", "true")
	fw, err := mw.CreateFormFile("file", "raw.bin")
	if err != nil {
		t.Fatalf("create multipart file: %v", err)
	}
	mpPayload := []byte("multipart binary \x00\xff replacement")
	_, _ = fw.Write(mpPayload)
	_ = mw.Close()

	mpSum := sha256.Sum256(mpPayload)
	mpHash := hex.EncodeToString(mpSum[:])

	mpResp, err := http.Post(ts.URL+"/api/ssh/sftp/upload", mw.FormDataContentType(), &mpBuf)
	if err != nil {
		t.Fatalf("multipart upload request failed: %v", err)
	}
	mpBody, _ := io.ReadAll(mpResp.Body)
	_ = mpResp.Body.Close()
	if mpResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK for multipart overwrite upload, got %d: %s", mpResp.StatusCode, string(mpBody))
	}
	var mpOut map[string]interface{}
	_ = json.Unmarshal(mpBody, &mpOut)
	wantBak := mpOut["remote_path"].(string) + ".bak"
	if mpOut["sha256"] != mpHash || mpOut["backup_path"] != wantBak {
		t.Fatalf("unexpected multipart upload response: %+v", mpOut)
	}
	bakBytes, err := os.ReadFile(filepath.FromSlash(remotePath + ".bak"))
	if err != nil || !bytes.Equal(bakBytes, rawPayload) {
		t.Fatalf("backup file mismatch (err=%v)", err)
	}

	// 4. Streaming download via GET /api/ssh/sftp/download verifies bytes and X-Transfer-SHA256 trailer
	dlURL := fmt.Sprintf("%s/api/ssh/sftp/download?host_or_id=api-sftp-box&remote_path=%s",
		ts.URL, url.QueryEscape(remotePath))
	dlResp, err := http.Get(dlURL)
	if err != nil {
		t.Fatalf("download request failed: %v", err)
	}
	dlBytes, _ := io.ReadAll(dlResp.Body)
	_ = dlResp.Body.Close()
	if dlResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK for download, got %d", dlResp.StatusCode)
	}
	if !bytes.Equal(dlBytes, mpPayload) {
		t.Fatalf("downloaded bytes mismatch")
	}
	if gotTrailer := dlResp.Trailer.Get("X-Transfer-SHA256"); gotTrailer != mpHash {
		t.Fatalf("expected X-Transfer-SHA256 trailer %q, got %q", mpHash, gotTrailer)
	}

	// 5. Missing file returns 404 Not Found
	missURL := fmt.Sprintf("%s/api/ssh/sftp/download?host_or_id=api-sftp-box&remote_path=%s",
		ts.URL, url.QueryEscape(remoteRoot+"/does-not-exist.bin"))
	missResp, err := http.Get(missURL)
	if err != nil {
		t.Fatalf("missing download request failed: %v", err)
	}
	_ = missResp.Body.Close()
	if missResp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 Not Found for missing remote file, got %d", missResp.StatusCode)
	}

	// 6. Host-to-host stateless REST transfer via POST /api/ssh/sftp/transfer
	portB, remoteRootB, stopSSHB := startMockAPISSHSFTPServer(t)
	defer stopSSHB()
	sessB := &model.Session{
		ID:       "api-sftp-2",
		Name:     "api-sftp-box-b",
		Protocol: model.ProtocolSSH,
		Host:     "127.0.0.1",
		Port:     portB,
		Username: "tester",
		AuthType: model.AuthTypePassword,
		Password: "secret",
	}
	if err := srv.db.SaveSession(sessB); err != nil {
		t.Fatalf("save session B: %v", err)
	}

	dstPathB := remoteRootB + "/copied/from_a.bin"
	txBody, _ := json.Marshal(map[string]interface{}{
		"src_host": "api-sftp-box",
		"src_path": remotePath,
		"dst_host": "api-sftp-box-b",
		"dst_path": dstPathB,
	})
	txResp, err := http.Post(ts.URL+"/api/ssh/sftp/transfer", "application/json", bytes.NewReader(txBody))
	if err != nil {
		t.Fatalf("POST /api/ssh/sftp/transfer failed: %v", err)
	}
	txRespBytes, _ := io.ReadAll(txResp.Body)
	_ = txResp.Body.Close()
	if txResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK for host-to-host transfer, got %d: %s", txResp.StatusCode, string(txRespBytes))
	}
	var txOut map[string]interface{}
	_ = json.Unmarshal(txRespBytes, &txOut)
	if txOut["sha256"] != mpHash {
		t.Fatalf("unexpected host-to-host sha256: %+v", txOut)
	}
	gotB, err := os.ReadFile(filepath.FromSlash(dstPathB))
	if err != nil || !bytes.Equal(gotB, mpPayload) {
		t.Fatalf("host-to-host destination bytes mismatch (err=%v)", err)
	}
}

func TestRemotePathHelpersCrossPlatform(t *testing.T) {
	// remoteBaseName: Linux paths untouched, Windows drive paths extract leaf filename
	baseCases := []struct {
		in   string
		want string
	}{
		{"/var/log/app.log", "app.log"},
		{"/tmp/weird\\linux-file.txt", "weird\\linux-file.txt"},
		{`C:\Users\Madgosht\Downloads\strata-poly\_poly16.zip`, "_poly16.zip"},
		{"/C:/Users/Madgosht/Downloads/_poly16.zip", "_poly16.zip"},
		{"C:/Users/Madgosht/Downloads", "Downloads"},
	}
	for _, tc := range baseCases {
		if got := remoteBaseName(tc.in); got != tc.want {
			t.Errorf("remoteBaseName(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	// clientUploadFileName strips both POSIX and Windows client path prefixes
	uploadNameCases := []struct {
		in   string
		want string
	}{
		{"report.pdf", "report.pdf"},
		{"/home/user/report.pdf", "report.pdf"},
		{`C:\fakepath\report.pdf`, "report.pdf"},
		{"..", "upload.bin"},
	}
	for _, tc := range uploadNameCases {
		if got := clientUploadFileName(tc.in); got != tc.want {
			t.Errorf("clientUploadFileName(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	// joinRemotePath preserves POSIX paths and normalizes Windows drive directories
	if got := joinRemotePath("/var/www", "index.html"); got != "/var/www/index.html" {
		t.Errorf("joinRemotePath POSIX = %q", got)
	}
	if got := joinRemotePath(`C:\Users\Madgosht\Downloads\`, "_poly16.zip"); got != "C:/Users/Madgosht/Downloads/_poly16.zip" {
		t.Errorf("joinRemotePath Windows = %q", got)
	}
}
