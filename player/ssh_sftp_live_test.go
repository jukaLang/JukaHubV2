package main

// ssh_sftp_live_test.go — the SFTP server driven by a real OpenSSH `sftp`
// client, not by Go's client library. It signs in with a key from an
// authorized_keys file, makes folders, uploads, lists, downloads, renames and
// deletes, sends a name with spaces and non-ASCII letters, and moves a 2 MB
// file both ways and compares its hash. Then it checks a wrong key, a shell
// request and read-only mode.
//
// The client must be installed: the test skips itself unless LIVE_SFTP=1 and an
// `sftp` program is found (Git Bash's, or Windows' own OpenSSH).

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/pem"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

// liveSFTPClient finds the OpenSSH sftp program: LIVE_SFTP_BIN, PATH, or
// Windows' own OpenSSH.
func liveSFTPClient(t *testing.T) string {
	t.Helper()
	if bin := strings.TrimSpace(os.Getenv("LIVE_SFTP_BIN")); bin != "" {
		return bin
	}
	if bin, err := exec.LookPath("sftp"); err == nil {
		return bin
	}
	win := filepath.Join(os.Getenv("SystemRoot"), "System32", "OpenSSH", "sftp.exe")
	if _, err := os.Stat(win); err == nil {
		return win
	}
	t.Skip("no sftp client found: set LIVE_SFTP_BIN")
	return ""
}

func liveSFTPKey(t *testing.T) (authorized string, privatePath string) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatalf("public key: %v", err)
	}
	block, err := ssh.MarshalPrivateKey(priv, "jukahub live sftp")
	if err != nil {
		t.Fatalf("marshal private key: %v", err)
	}
	privatePath = filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(privatePath, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatalf("write private key: %v", err)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshPub))), privatePath
}

// liveSFTPBatch runs one sftp batch against the server and returns its output.
func liveSFTPBatch(t *testing.T, bin string, port int, key string, batch string) (string, error) {
	t.Helper()
	batchPath := filepath.Join(t.TempDir(), "batch.txt")
	if err := os.WriteFile(batchPath, []byte(batch), 0o600); err != nil {
		t.Fatalf("write batch: %v", err)
	}
	args := []string{"-b", batchPath, "-P", strconv.Itoa(port), "-i", key,
		"-o", "StrictHostKeyChecking=no", "-o", "UserKnownHostsFile=" + os.DevNull,
		"-o", "IdentitiesOnly=yes", "-o", "PreferredAuthentications=publickey",
		"-o", "BatchMode=yes", sshUserName + "@127.0.0.1"}
	cmd := exec.Command(bin, args...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func sftpQuote(path string) string { return `"` + filepath.ToSlash(path) + `"` }

func TestLiveSFTPWithOpenSSHClient(t *testing.T) {
	if os.Getenv("LIVE_SFTP") != "1" {
		t.Skip("live SFTP check: set LIVE_SFTP=1 to run it")
	}
	bin := liveSFTPClient(t)
	authorized, keyPath := liveSFTPKey(t)

	keyDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(keyDir, sshKeysFileName), []byte(authorized+"\n"), 0o600); err != nil {
		t.Fatalf("write authorized_keys: %v", err)
	}
	t.Setenv("JUKAHUB_SSH_KEY_DIR", keyDir)
	t.Setenv("JUKAHUB_SSH_READONLY", "")

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "hello.txt"), []byte("hello from device"), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := sshSrv.startAt(root, "127.0.0.1:0"); err != nil {
		t.Fatalf("start SSH server: %v", err)
	}
	t.Cleanup(sshSrv.Stop)
	port := sshSrv.Port()
	t.Logf("server on 127.0.0.1:%d, host key %s, client %s", port, sshSrv.Fingerprint(), bin)

	work := t.TempDir()
	upload := filepath.Join(work, "from laptop.txt")
	if err := os.WriteFile(upload, []byte("from the laptop"), 0o644); err != nil {
		t.Fatalf("local upload: %v", err)
	}
	// A 2 MB file, to move the real file in blocks rather than one packet.
	big := filepath.Join(work, "big.bin")
	bigData := make([]byte, 2<<20)
	if _, err := rand.Read(bigData); err != nil {
		t.Fatalf("random data: %v", err)
	}
	if err := os.WriteFile(big, bigData, 0o600); err != nil {
		t.Fatalf("big file: %v", err)
	}
	downloaded := filepath.Join(work, "big-back.bin")
	unicode := filepath.Join(work, "héllo wörld.txt")
	if err := os.WriteFile(unicode, []byte("unicode name"), 0o644); err != nil {
		t.Fatalf("unicode file: %v", err)
	}

	batch := strings.Join([]string{
		"mkdir /up",
		"put " + sftpQuote(upload) + " /up/note.txt",
		"ls -l /up",
		"get /hello.txt " + sftpQuote(filepath.Join(work, "hello-back.txt")),
		"put " + sftpQuote(unicode) + " " + sftpQuote("/up/héllo wörld.txt"),
		"get " + sftpQuote("/up/héllo wörld.txt") + " " + sftpQuote(filepath.Join(work, "unicode-back.txt")),
		"put " + sftpQuote(big) + " /up/big.bin",
		"get /up/big.bin " + sftpQuote(downloaded),
		"ls -l /up/big.bin",
		"rename /up/note.txt /up/renamed.txt",
		"rm " + sftpQuote("/up/héllo wörld.txt"),
		"rm /up/renamed.txt",
		"rm /up/big.bin",
		"rmdir /up",
		"",
	}, "\n")
	out, err := liveSFTPBatch(t, bin, port, keyPath, batch)
	t.Logf("sftp output:\n%s", out)
	if err != nil {
		t.Fatalf("sftp batch failed: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(root, "up", "note.txt")); err == nil {
		t.Fatalf("a removed upload is still on disk: %q", data)
	}
	if got, err := os.ReadFile(filepath.Join(work, "hello-back.txt")); err != nil || string(got) != "hello from device" {
		t.Fatalf("download = %q, %v", got, err)
	}
	if got, err := os.ReadFile(downloaded); err != nil {
		t.Fatalf("big download: %v", err)
	} else if sha256.Sum256(got) != sha256.Sum256(bigData) || len(got) != len(bigData) {
		t.Fatalf("big file came back changed: %d bytes, want %d", len(got), len(bigData))
	}
	if got, err := os.ReadFile(filepath.Join(work, "unicode-back.txt")); err != nil || string(got) != "unicode name" {
		t.Fatalf("name with non-ASCII letters = %q, %v", got, err)
	}
	for _, gone := range []string{"up/note.txt", "up/renamed.txt", "up/héllo wörld.txt", "up/big.bin", "up"} {
		if _, err := os.Stat(filepath.Join(root, gone)); err == nil {
			t.Errorf("the client's remove left %q", gone)
		}
	}

	// A key that is not in authorized_keys gets nowhere.
	_, otherKey := liveSFTPKey(t)
	if out, err := liveSFTPBatch(t, bin, port, otherKey, "ls /\n"); err == nil {
		t.Fatalf("an unauthorized key signed in:\n%s", out)
	}

	// The server serves SFTP only: a shell must be refused.
	sshBin := strings.TrimSuffix(bin, "sftp") + "ssh"
	shell := exec.Command(sshBin, "-p", strconv.Itoa(port), "-i", keyPath,
		"-o", "StrictHostKeyChecking=no", "-o", "UserKnownHostsFile="+os.DevNull,
		"-o", "IdentitiesOnly=yes", "-o", "BatchMode=yes", sshUserName+"@127.0.0.1", "id")
	if out, err := shell.CombinedOutput(); err == nil {
		t.Fatalf("the server ran a shell command:\n%s", out)
	}

	// Read-only mode refuses writes and leaves the card unchanged.
	sshSrv.Stop()
	t.Setenv("JUKAHUB_SSH_READONLY", "1")
	if err := sshSrv.startAt(root, "127.0.0.1:0"); err != nil {
		t.Fatalf("start read-only: %v", err)
	}
	out, err = liveSFTPBatch(t, bin, sshSrv.Port(), keyPath, "put "+sftpQuote(upload)+" /readonly.txt\n")
	if err == nil {
		t.Fatalf("read-only mode accepted a write:\n%s", out)
	}
	if _, statErr := os.Stat(filepath.Join(root, "readonly.txt")); statErr == nil {
		t.Fatal("read-only mode wrote the file")
	}
	if out, err := liveSFTPBatch(t, bin, sshSrv.Port(), keyPath, "ls /\n"); err != nil {
		t.Fatalf("read-only mode refused a listing: %v\n%s", err, out)
	}
}
