package ssh

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"binome/internal/logging"
	"binome/internal/model"
	"golang.org/x/crypto/ssh"
)

// KnownHostStore is the persistence interface required for trust-on-first-use (TOFU)
// host key verification. *db.Store satisfies it.
type KnownHostStore interface {
	GetKnownHost(host string, port int, keyType string) (*model.KnownHost, error)
	GetKnownHostsForEndpoint(host string, port int) ([]model.KnownHost, error)
	SaveKnownHost(host string, port int, keyType, publicKey, fingerprint string) error
	TouchKnownHost(id int64)
}

var (
	defaultHostKeyStore   KnownHostStore
	defaultHostKeyStoreMu sync.RWMutex
)

// SetKnownHostStore registers the store used to verify and persist SSH host keys.
func SetKnownHostStore(s KnownHostStore) {
	defaultHostKeyStoreMu.Lock()
	defaultHostKeyStore = s
	defaultHostKeyStoreMu.Unlock()
}

func getKnownHostStore() KnownHostStore {
	defaultHostKeyStoreMu.RLock()
	defer defaultHostKeyStoreMu.RUnlock()
	return defaultHostKeyStore
}

// HostKeyMismatchError is returned when a server presents a host key that differs from the
// previously trusted key for that (host, port, keyType).
type HostKeyMismatchError struct {
	Host                 string `json:"host"`
	Port                 int    `json:"port"`
	KeyType              string `json:"key_type"`
	ExpectedFingerprint  string `json:"expected_fingerprint"`
	PresentedFingerprint string `json:"presented_fingerprint"`
}

func (e *HostKeyMismatchError) Error() string {
	return fmt.Sprintf(
		"REMOTE HOST IDENTIFICATION HAS CHANGED for %s:%d (%s): expected %s, server presented %s. "+
			"This could indicate a man-in-the-middle attack or a reinstalled host. "+
			"Forget the old host key in Binôme (Known Hosts) or via ssh_forget_host_key to re-trust",
		e.Host, e.Port, e.KeyType, e.ExpectedFingerprint, e.PresentedFingerprint,
	)
}

// UnknownHostKeyError is returned under StrictHostKeyChecking=yes when no trusted key is on record.
type UnknownHostKeyError struct {
	Host        string `json:"host"`
	Port        int    `json:"port"`
	KeyType     string `json:"key_type"`
	Fingerprint string `json:"fingerprint"`
}

func (e *UnknownHostKeyError) Error() string {
	return fmt.Sprintf(
		"host key verification failed for %s:%d: unknown %s key (%s) and StrictHostKeyChecking=yes",
		e.Host, e.Port, e.KeyType, e.Fingerprint,
	)
}

// hostKeyCallbackFor builds the ssh.HostKeyCallback for a session using OpenSSH
// StrictHostKeyChecking semantics ("accept-new" by default), consulting the database
// known_hosts table and any standard ~/.ssh/known_hosts file if mounted.
func hostKeyCallbackFor(sess *model.Session) ssh.HostKeyCallback {
	policy := model.NormalizeHostKeyPolicy(sess.StrictHostKeyChecking)
	if policy == model.HostKeyPolicyAcceptNew {
		if envPol := os.Getenv("SSH_STRICT_HOST_KEY_CHECKING"); envPol != "" {
			policy = model.NormalizeHostKeyPolicy(envPol)
		}
	}

	targetHost := strings.ToLower(strings.TrimSpace(sess.Host))
	targetPort := sess.Port
	if targetPort <= 0 {
		targetPort = 22
	}

	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		keyType := key.Type()
		pubB64 := base64.StdEncoding.EncodeToString(key.Marshal())
		fp := ssh.FingerprintSHA256(key)

		if policy == model.HostKeyPolicyNo {
			return nil
		}

		store := getKnownHostStore()

		// 1. Check the Binôme database known_hosts table.
		if store != nil {
			known, err := store.GetKnownHost(targetHost, targetPort, keyType)
			if err == nil && known != nil {
				if known.PublicKey == pubB64 {
					go store.TouchKnownHost(known.ID)
					return nil
				}
				return &HostKeyMismatchError{
					Host:                 targetHost,
					Port:                 targetPort,
					KeyType:              keyType,
					ExpectedFingerprint:  known.Fingerprint,
					PresentedFingerprint: fp,
				}
			}
		}

		// 2. Check optional OpenSSH known_hosts file (KNOWN_HOSTS_FILE or ~/.ssh/known_hosts).
		if matched, mismatchFP := checkOpenSSHKnownHosts(targetHost, targetPort, key); matched {
			if store != nil {
				_ = store.SaveKnownHost(targetHost, targetPort, keyType, pubB64, fp)
			}
			return nil
		} else if mismatchFP != "" {
			return &HostKeyMismatchError{
				Host:                 targetHost,
				Port:                 targetPort,
				KeyType:              keyType,
				ExpectedFingerprint:  mismatchFP,
				PresentedFingerprint: fp,
			}
		}

		// 3. Under StrictHostKeyChecking=yes, also fail if a different key type is already pinned
		// or if the host is completely unknown.
		if policy == model.HostKeyPolicyYes {
			return &UnknownHostKeyError{
				Host:        targetHost,
				Port:        targetPort,
				KeyType:     keyType,
				Fingerprint: fp,
			}
		}

		// 4. accept-new (TOFU): if another key is already recorded for this endpoint,
		// allow if an identical key was just inserted by a concurrent connection; otherwise
		// reject an unexpected key-type switch unless the user explicitly forgets the host.
		// If no key exists for the endpoint at all, trust and persist on first connection.
		if store != nil {
			existing, err := store.GetKnownHostsForEndpoint(targetHost, targetPort)
			if err == nil && len(existing) > 0 {
				for _, ex := range existing {
					if ex.KeyType == keyType && ex.PublicKey == pubB64 {
						return nil
					}
				}
				return &HostKeyMismatchError{
					Host:                 targetHost,
					Port:                 targetPort,
					KeyType:              keyType,
					ExpectedFingerprint:  existing[0].Fingerprint + " (" + existing[0].KeyType + ")",
					PresentedFingerprint: fp,
				}
			}
			if err := store.SaveKnownHost(targetHost, targetPort, keyType, pubB64, fp); err != nil {
				logging.Warnf("[SSH] warning: failed to record known host %s:%d: %v", targetHost, targetPort, err)
			} else {
				logging.Infof("[SSH] Permanently added '%s:%d' (%s %s) to the list of known hosts", targetHost, targetPort, keyType, fp)
			}
		}
		return nil
	}
}

// checkOpenSSHKnownHosts inspects KNOWN_HOSTS_FILE or ~/.ssh/known_hosts for a matching
// plain or hashed (`|1|salt|hash`) host entry.
func checkOpenSSHKnownHosts(host string, port int, presented ssh.PublicKey) (matched bool, mismatchFingerprint string) {
	var paths []string
	if p := strings.TrimSpace(os.Getenv("KNOWN_HOSTS_FILE")); p != "" {
		paths = append(paths, p)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		paths = append(paths, filepath.Join(home, ".ssh", "known_hosts"))
	}

	candidates := []string{host}
	if port != 22 && port > 0 {
		candidates = []string{fmt.Sprintf("[%s]:%d", host, port)}
	}

	presentedBytes := presented.Marshal()
	for _, p := range paths {
		rest, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		for len(rest) > 0 {
			marker, hosts, pubKey, _, next, err := ssh.ParseKnownHosts(rest)
			rest = next
			if err != nil {
				continue
			}
			if marker == "revoked" || marker == "cert-authority" {
				continue
			}
			if !hostMatchesAny(candidates, hosts) {
				continue
			}
			if pubKey.Type() != presented.Type() {
				continue
			}
			if string(pubKey.Marshal()) == string(presentedBytes) {
				return true, ""
			}
			mismatchFingerprint = ssh.FingerprintSHA256(pubKey)
		}
	}
	return false, mismatchFingerprint
}

func hostMatchesAny(candidates, patterns []string) bool {
	for _, c := range candidates {
		for _, pat := range patterns {
			if strings.EqualFold(c, pat) {
				return true
			}
			// OpenSSH hashed host format: |1|base64(salt)|base64(hmac-sha1(salt, host))
			if strings.HasPrefix(pat, "|1|") {
				parts := strings.Split(pat, "|")
				if len(parts) == 4 {
					salt, err1 := base64.StdEncoding.DecodeString(parts[2])
					want, err2 := base64.StdEncoding.DecodeString(parts[3])
					if err1 == nil && err2 == nil {
						mac := hmac.New(sha1.New, salt)
						mac.Write([]byte(c))
						if hmac.Equal(mac.Sum(nil), want) {
							return true
						}
					}
				}
			}
		}
	}
	return false
}
