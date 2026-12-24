package launcher

import (
	"bufio"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type Secrets struct {
	JWTSigningSecret     string
	AuthEncryptionSecret string
	ModelProviderSecret  string
	ServiceToken         string
	DelegationPrivateKey string
	PoolEncryptionKey    string
	GuardrailsCloak      string

	BillingServiceToken  string
	BillingOpsToken      string
	BillingDepositSecret string

	VersionedPrices bool
}

const versionedPricesKey = "TOKEVO_LITE_VERSIONED_PRICES"

type secretSpec struct {
	name string
	gen  func() (string, error)
	get  func(*Secrets) *string
}

var secretSpecs = []secretSpec{
	{"TOKEVO_LITE_JWT_SIGNING_SECRET", randomHex, func(s *Secrets) *string { return &s.JWTSigningSecret }},
	{"TOKEVO_LITE_AUTH_ENCRYPTION_SECRET", randomHex, func(s *Secrets) *string { return &s.AuthEncryptionSecret }},
	{"TOKEVO_LITE_MODEL_PROVIDER_SECRET", randomHex, func(s *Secrets) *string { return &s.ModelProviderSecret }},
	{"TOKEVO_LITE_SERVICE_TOKEN", serviceToken, func(s *Secrets) *string { return &s.ServiceToken }},
	{"TOKEVO_LITE_DELEGATION_PRIVATE_KEY", ed25519Key, func(s *Secrets) *string { return &s.DelegationPrivateKey }},
	{"TOKEVO_LITE_POOL_ENCRYPTION_KEY", randomHex, func(s *Secrets) *string { return &s.PoolEncryptionKey }},
	{"TOKEVO_LITE_GUARDRAILS_CLOAK_SECRET", randomHex, func(s *Secrets) *string { return &s.GuardrailsCloak }},
}

var billingSpecs = []secretSpec{
	{"TOKEVO_LITE_BILLING_SERVICE_TOKEN", serviceToken, func(s *Secrets) *string { return &s.BillingServiceToken }},
	{"TOKEVO_LITE_BILLING_OPS_TOKEN", serviceToken, func(s *Secrets) *string { return &s.BillingOpsToken }},
	{"TOKEVO_LITE_BILLING_DEPOSIT_SECRET", randomHex, func(s *Secrets) *string { return &s.BillingDepositSecret }},
}

func randomHex() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func serviceToken() (string, error) {
	v, err := randomHex()
	return "svc_lite_" + v, err
}

func ed25519Key() (string, error) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(priv), nil
}

var lockWait = 30 * time.Second

func LoadSecrets(path string, getenv func(string) string, freshDatabase func() error) (Secrets, error) {
	dataDir := filepath.Dir(filepath.Dir(path))
	if info, err := os.Stat(dataDir); err != nil || !info.IsDir() {
		return Secrets{}, fmt.Errorf("data directory %s does not exist: mount a volume there (the Compose file mounts lite-data at /data) or create it before starting Tokevo Lite; Lite does not create it", dataDir)
	}
	if err := secretsInsideDataDir(path, dataDir); err != nil {
		return Secrets{}, err
	}
	unlock, err := lockFile(path + ".lock")
	if err != nil {
		return Secrets{}, err
	}
	defer unlock()
	if err := secretsInsideDataDir(path, dataDir); err != nil {
		return Secrets{}, err
	}
	s, _, err := loadSecrets(path, getenv, true, freshDatabase)
	if err != nil {
		return Secrets{}, err
	}
	if err := syncUpTo(filepath.Dir(path), filepath.Dir(dataDir)); err != nil {
		return Secrets{}, fmt.Errorf("sync secrets directory: %w", err)
	}
	return s, nil
}

func secretsInsideDataDir(path, dataDir string) error {
	data, err := filepath.EvalSymlinks(dataDir)
	if err != nil {
		return fmt.Errorf("resolve the data directory %s: %w", dataDir, err)
	}
	for _, p := range []string{path + ".lock", path} {
		if info, err := os.Lstat(p); err == nil && info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s is a symlink: the secrets must be regular files inside the data directory %s (remove the symlink)", p, dataDir)
		}
	}
	for _, p := range []string{filepath.Dir(path), path + ".lock", path} {
		resolved, err := resolveExisting(p)
		if err != nil {
			return fmt.Errorf("resolve %s: %w", p, err)
		}
		if !within(resolved, data) {
			return fmt.Errorf("%s resolves to %s, outside the data directory %s: the secrets must live inside it (remove the symlink)", p, resolved, dataDir)
		}
	}
	return nil
}

func syncUpTo(dir, root string) error {
	dir, root = filepath.Clean(dir), filepath.Clean(root)
	for {
		if err := syncDirFn(dir); err != nil {
			return fmt.Errorf("%s: %w", dir, err)
		}
		parent := filepath.Dir(dir)
		if dir == root || parent == dir {
			return nil
		}
		dir = parent
	}
}

var syncDirFn = syncDir

func ReadSecrets(path string, getenv func(string) string) (Secrets, error) {
	if err := secretsInsideDataDir(path, filepath.Dir(filepath.Dir(path))); err != nil {
		return Secrets{}, err
	}
	s, _, err := loadSecrets(path, getenv, false, nil)
	return s, err
}

func loadSecrets(path string, getenv func(string) string, generate bool, freshDatabase func() error) (Secrets, bool, error) {
	stored, err := readEnvFile(path)
	if err != nil {
		return Secrets{}, false, err
	}
	_, statErr := os.Stat(path)
	fresh := errors.Is(statErr, os.ErrNotExist)
	if statErr != nil && !fresh {
		return Secrets{}, false, fmt.Errorf("read secrets: %w", statErr)
	}
	if !generate && fresh {
		return Secrets{}, false, fmt.Errorf("%s does not exist: start Tokevo Lite once so it initializes its secrets, then retry", path)
	}
	var missing []string
	for _, spec := range secretSpecs {
		if getenv(spec.name) == "" && stored[spec.name] == "" {
			missing = append(missing, spec.name)
		}
	}
	if !fresh && len(missing) > 0 {
		return Secrets{}, false, fmt.Errorf("%s exists but lacks %s; restore them from your backup (or set them as environment variables). Tokevo Lite does not generate new keys for an existing install, because data encrypted with the old keys would become unreadable", path, strings.Join(missing, ", "))
	}
	if fresh && len(missing) > 0 {
		if freshDatabase == nil {
			return Secrets{}, false, fmt.Errorf("%s does not exist and no database check was given: refusing to generate keys", path)
		}
		if err := freshDatabase(); err != nil {
			return Secrets{}, false, err
		}
		stored[versionedPricesKey] = "true"
	}
	specs := secretSpecs
	if billing, err := billingEnabled(getenv); err != nil {
		return Secrets{}, false, err
	} else if billing && generate {
		specs = append(append([]secretSpec{}, secretSpecs...), billingSpecs...)
	}
	var s Secrets
	changed := false
	for _, spec := range specs {
		field := spec.get(&s)
		switch {
		case getenv(spec.name) != "":
			*field = getenv(spec.name)
		case stored[spec.name] != "":
			*field = stored[spec.name]
		default:
			v, err := spec.gen()
			if err != nil {
				return Secrets{}, false, fmt.Errorf("generate %s: %w", spec.name, err)
			}
			*field = v
			stored[spec.name] = v
			changed = true
		}
	}
	if err := s.validate(specs); err != nil {
		return Secrets{}, false, err
	}
	s.VersionedPrices = stored[versionedPricesKey] == "true"
	if changed || fresh {
		if err := writeEnvFile(path, stored); err != nil {
			return Secrets{}, false, err
		}
	}
	return s, fresh, nil
}

func lockFile(path string) (func(), error) {
	if err := mkdirDurable(filepath.Dir(path)); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|secretOpenFlags, 0o600) //nolint:gosec // G304: the lock path inside the validated data directory
	if err != nil {
		return nil, fmt.Errorf("lock secrets: %s must be a regular file: %w", path, err)
	}
	if err := requireRegular(f, path); err != nil {
		_ = f.Close()
		return nil, err
	}
	deadline := time.Now().Add(lockWait)
	for {
		err := tryLock(f)
		if err == nil {
			return func() { _ = f.Close() }, nil
		}
		if time.Now().After(deadline) {
			_ = f.Close()
			return nil, fmt.Errorf("lock secrets: another process has held %s for %s: %w", path, lockWait, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (s Secrets) Fingerprint() string {
	lines := make([]string, 0, len(secretSpecs))
	for _, spec := range secretSpecs {
		lines = append(lines, spec.name+"="+*spec.get(&s))
	}
	sort.Strings(lines)
	h := sha256.New()
	for _, l := range lines {
		h.Write([]byte(l))
		h.Write([]byte{10})
	}
	return hex.EncodeToString(h.Sum(nil))
}

var bearerToken68 = regexp.MustCompile(`^[A-Za-z0-9._~+/-]+=*$`)

const maxSecretLength = 512

func (s Secrets) validate(specs []secretSpec) error {
	for _, spec := range specs {
		v := *spec.get(&s)
		if len(v) < 32 || len(v) > maxSecretLength {
			return fmt.Errorf("%s must be 32 to %d characters", spec.name, maxSecretLength)
		}
		for i := 0; i < len(v); i++ {
			if v[i] < 0x21 || v[i] > 0x7e {
				return fmt.Errorf("%s must contain only visible ASCII characters (no spaces, control characters or non-ASCII)", spec.name)
			}
		}
	}
	if !bearerToken68.MatchString(s.ServiceToken) {
		return errors.New("TOKEVO_LITE_SERVICE_TOKEN must be a Bearer token: letters, digits and - . _ ~ + /, optionally ending in =")
	}
	for _, token := range []string{s.BillingServiceToken, s.BillingOpsToken} {
		if token != "" && !bearerToken68.MatchString(token) {
			return errors.New("TOKEVO_LITE_BILLING_SERVICE_TOKEN and TOKEVO_LITE_BILLING_OPS_TOKEN must be Bearer tokens: letters, digits and - . _ ~ + /, optionally ending in =")
		}
	}
	if s.BillingServiceToken != "" && s.BillingServiceToken == s.BillingOpsToken {
		return errors.New("TOKEVO_LITE_BILLING_SERVICE_TOKEN and TOKEVO_LITE_BILLING_OPS_TOKEN must differ")
	}
	key, err := base64.StdEncoding.DecodeString(s.DelegationPrivateKey)
	if err != nil || len(key) != ed25519.PrivateKeySize ||
		!bytes.Equal(ed25519.NewKeyFromSeed(key[:ed25519.SeedSize]), key) {
		return errors.New("TOKEVO_LITE_DELEGATION_PRIVATE_KEY must be a base64 Ed25519 private key (64 bytes: seed followed by its public key)")
	}
	return nil
}

func requireRegular(f *os.File, path string) error {
	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("stat %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file (%s): the secrets must be regular files inside the data directory", path, info.Mode().Type())
	}
	return nil
}

func readEnvFile(path string) (map[string]string, error) {
	out := map[string]string{}
	f, err := os.OpenFile(path, os.O_RDONLY|secretOpenFlags, 0) //nolint:gosec // G304: lite.env inside the validated data directory
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read secrets: %s must be a regular file inside the data directory: %w", path, err)
	}
	defer f.Close()
	if err := requireRegular(f, path); err != nil {
		return nil, err
	}
	if info, err := f.Stat(); err == nil && checkPrivateMode && info.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("%s is readable or writable by group or others (mode %04o): restrict it with `chmod 600 %s` (and keep its owner the user Tokevo Lite runs as), then start again", path, info.Mode().Perm(), path)
	}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if ok {
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return out, sc.Err()
}

func mkdirDurable(dir string) error {
	dir = filepath.Clean(dir)
	var missing []string
	for d := dir; ; {
		info, err := os.Stat(d)
		if err == nil {
			if !info.IsDir() {
				return fmt.Errorf("create directory %s: %s is not a directory", dir, d)
			}
			break
		}
		if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("create directory %s: %w", dir, err)
		}
		missing = append(missing, d)
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
		d = parent
	}
	for i := len(missing) - 1; i >= 0; i-- {
		d := missing[i]
		if err := os.Mkdir(d, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return fmt.Errorf("create directory %s: %w", d, err)
		}
		if err := syncDirFn(filepath.Dir(d)); err != nil {
			return fmt.Errorf("sync %s: %w", filepath.Dir(d), err)
		}
	}
	return nil
}

func writeEnvFile(path string, values map[string]string) error {
	if err := mkdirDurable(filepath.Dir(path)); err != nil {
		return err
	}
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("# Generated by Tokevo Lite on first boot. Back this file up with the database:\n")
	b.WriteString("# losing it signs everyone out and makes stored provider keys unreadable.\n")
	for _, k := range keys {
		fmt.Fprintf(&b, "%s=%s\n", k, values[k])
	}
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("write secrets: %w", err)
	}
	tmp := f.Name()
	_, werr := f.WriteString(b.String())
	if werr == nil {
		werr = f.Chmod(0o600)
	}
	if werr == nil {
		werr = f.Sync()
	}
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(tmp, path)
	}
	if werr != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("write secrets: %w", werr)
	}
	if err := syncDirFn(filepath.Dir(path)); err != nil {
		return fmt.Errorf("write secrets: sync directory: %w", err)
	}
	return nil
}
