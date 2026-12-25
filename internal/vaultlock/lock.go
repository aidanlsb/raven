// Package vaultlock serializes vault file mutations across processes with a
// short exclusive lock. Callers hold the lock only for the read-modify-write
// critical section so concurrent rvn invocations cannot lose updates.
package vaultlock

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/aidanlsb/raven/internal/filelock"
)

const (
	vaultWriteLockName = "write.lock"
	fileLocksDir       = "write-locks"
)

type heldLock struct {
	mu    sync.Mutex
	owner uint64
	depth int
	file  *os.File
}

var heldLocks sync.Map

// AcquireVault takes the vault-wide exclusive write lock. An empty vaultPath
// is a no-op so tests that mutate a standalone file still run. Nested calls
// from the same goroutine are reentrant.
func AcquireVault(vaultPath string) (func(), error) {
	if strings.TrimSpace(vaultPath) == "" {
		return func() {}, nil
	}
	absVault, err := filepath.Abs(vaultPath)
	if err != nil {
		return nil, fmt.Errorf("resolve vault for write lock: %w", err)
	}
	ravenDir := filepath.Join(absVault, ".raven")
	if err := os.MkdirAll(ravenDir, 0o755); err != nil {
		return nil, fmt.Errorf("create .raven directory: %w", err)
	}
	return lockPath(filepath.Join(ravenDir, vaultWriteLockName))
}

// AcquireFile takes an exclusive per-file lock. The lock lives on a sidecar
// inode so it survives the rename performed by atomicfile.WriteFile.
func AcquireFile(vaultPath, destPath string) (func(), error) {
	lockFilePath, err := fileLockPath(vaultPath, destPath)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(lockFilePath), 0o755); err != nil {
		return nil, fmt.Errorf("create write lock directory: %w", err)
	}
	return lockPath(lockFilePath)
}

// BeginMutation acquires the vault write lock, then the destination file lock,
// and returns a release function. Lock order is always vault then file.
func BeginMutation(vaultPath, destPath string) (func(), error) {
	releaseVault, err := AcquireVault(vaultPath)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(destPath) == "" {
		return releaseVault, nil
	}
	releaseFile, err := AcquireFile(vaultPath, destPath)
	if err != nil {
		releaseVault()
		return nil, err
	}
	return func() {
		releaseFile()
		releaseVault()
	}, nil
}

func lockPath(path string) (func(), error) {
	state := lockState(path)
	gid := goroutineID()

	state.mu.Lock()
	if state.depth > 0 && state.owner == gid {
		state.depth++
		state.mu.Unlock()
		return func() { releasePath(state) }, nil
	}
	state.mu.Unlock()

	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open write lock: %w", err)
	}
	if err := filelock.LockExclusive(f); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("acquire write lock: %w", err)
	}

	state.mu.Lock()
	defer state.mu.Unlock()
	if state.depth > 0 && state.owner == gid {
		// Another nested acquire from this goroutine won the race after we
		// blocked; drop the extra descriptor and reuse the held lock.
		_ = filelock.Unlock(f)
		_ = f.Close()
		state.depth++
		return func() { releasePath(state) }, nil
	}
	state.owner = gid
	state.depth = 1
	state.file = f
	return func() { releasePath(state) }, nil
}

func releasePath(state *heldLock) {
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.depth == 0 {
		return
	}
	state.depth--
	if state.depth > 0 {
		return
	}
	if state.file != nil {
		_ = filelock.Unlock(state.file)
		_ = state.file.Close()
		state.file = nil
	}
	state.owner = 0
}

func lockState(path string) *heldLock {
	if existing, ok := heldLocks.Load(path); ok {
		return existing.(*heldLock)
	}
	created := &heldLock{}
	actual, _ := heldLocks.LoadOrStore(path, created)
	return actual.(*heldLock)
}

func goroutineID() uint64 {
	var buf [64]byte
	n := runtime.Stack(buf[:], false)
	fields := strings.Fields(string(buf[:n]))
	if len(fields) < 2 {
		return 0
	}
	id, err := strconv.ParseUint(fields[1], 10, 64)
	if err != nil {
		return 0
	}
	return id
}

func fileLockPath(vaultPath, destPath string) (string, error) {
	if p, ok := sidecarLockPath(vaultPath, destPath); ok {
		return p, nil
	}
	absDest, err := filepath.Abs(destPath)
	if err != nil {
		return "", fmt.Errorf("resolve destination for write lock: %w", err)
	}
	dir := filepath.Dir(absDest)
	base := filepath.Base(absDest)
	return filepath.Join(dir, "."+base+".rvn-write.lock"), nil
}

func sidecarLockPath(vaultPath, destPath string) (string, bool) {
	if vaultPath == "" {
		return "", false
	}
	absVault, err := filepath.Abs(vaultPath)
	if err != nil {
		return "", false
	}
	absDest, err := filepath.Abs(destPath)
	if err != nil {
		return "", false
	}
	relPath, err := filepath.Rel(absVault, absDest)
	if err != nil {
		return "", false
	}
	relPath = filepath.ToSlash(relPath)
	if relPath == "" || strings.HasPrefix(relPath, "../") || relPath == ".." {
		return "", false
	}
	sum := sha256.Sum256([]byte(relPath))
	name := hex.EncodeToString(sum[:]) + ".lock"
	return filepath.Join(absVault, ".raven", fileLocksDir, name), true
}
