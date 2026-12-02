package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

type State struct {
	path string
}

type persistedIdentity struct {
	Origin string `json:"backend_url"`
	Identity
}

func OpenState(path string) (*State, error) {
	if err := os.MkdirAll(path, 0700); err != nil {
		return nil, errors.New("cannot create the agent state directory")
	}
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return nil, errors.New("agent state directory must have permissions 0700")
	}
	return &State{path: path}, nil
}

func (s *State) Lock() (func(), error) {
	f, err := os.Open(s.path)
	if err != nil {
		return nil, errors.New("cannot open agent state directory")
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, errors.New("another agent process is using this state directory")
	}
	return func() { _ = f.Close() }, nil
}

func (s *State) Load(origin string) (Identity, error) {
	file := filepath.Join(s.path, "identity.json")
	info, err := os.Lstat(file)
	if errors.Is(err, os.ErrNotExist) {
		return Identity{}, errors.New("agent has no identity; run enroll first")
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > 8192 {
		return Identity{}, errors.New("identity.json must be a regular file with permissions 0600")
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return Identity{}, errors.New("cannot read agent identity")
	}
	var state persistedIdentity
	if json.Unmarshal(raw, &state) != nil || !state.Identity.valid() {
		return Identity{}, errors.New("invalid agent identity")
	}
	if origin != state.Origin {
		return Identity{}, errors.New("agent identity belongs to another backend origin")
	}
	return state.Identity, nil
}

func (s *State) Save(origin string, identity Identity) error {
	if err := s.write("identity.json", persistedIdentity{origin, identity}); err != nil {
		return errors.New("cannot persist agent identity; issue a replacement enrollment token")
	}
	return nil
}

type Status struct {
	HostID        string    `json:"host_id"`
	AgentID       string    `json:"agent_id"`
	ExpiresAt     time.Time `json:"credential_expires_at"`
	LastHeartbeat time.Time `json:"last_successful_heartbeat,omitempty"`
}

func (s *State) RecordHeartbeat(identity Identity) error {
	return s.write("status.json", Status{identity.HostID, identity.AgentID, identity.ExpiresAt, time.Now().UTC()})
}

func (s *State) Status(identity Identity) Status {
	result := Status{HostID: identity.HostID, AgentID: identity.AgentID, ExpiresAt: identity.ExpiresAt}
	raw, err := os.ReadFile(filepath.Join(s.path, "status.json"))
	var previous Status
	if err == nil && json.Unmarshal(raw, &previous) == nil && previous.AgentID == identity.AgentID {
		result.LastHeartbeat = previous.LastHeartbeat
	}
	return result
}

func (s *State) write(name string, value any) error {
	temp, err := os.CreateTemp(s.path, ".agent-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	defer temp.Close()
	if err := json.NewEncoder(temp).Encode(value); err != nil {
		return err
	}
	if err := temp.Sync(); err != nil {
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Rename(temp.Name(), filepath.Join(s.path, name)); err != nil {
		return err
	}
	dir, err := os.Open(s.path)
	if err != nil {
		return fmt.Errorf("open state directory: %w", err)
	}
	defer dir.Close()
	return dir.Sync()
}
