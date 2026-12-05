package collect

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/client"
)

const LogLineLimit = 4096

var containerID = regexp.MustCompile(`^[0-9a-f]{64}$`)
var errLogLimit = errors.New("log reading limit reached")

type LogEntry struct {
	Time   *time.Time `json:"timestamp"`
	Stream string     `json:"stream"`
	Text   string     `json:"text"`
}

type LogOptions struct {
	Since, Until string
	Tail         int
	Follow       bool
	ReadLimit    int64
}

func dockerResult(ctx context.Context, err error) string {
	switch {
	case err == nil:
		return "ok"
	case ctx.Err() != nil:
		return "timeout"
	case errdefs.IsNotFound(err):
		return "missing"
	case errdefs.IsConflict(err), errdefs.IsNotModified(err):
		return "state_conflict"
	default:
		return "docker_error"
	}
}

func actionAllowed(action, state string) bool {
	switch action {
	case "start":
		return state == "created" || state == "exited"
	case "stop", "restart", "pause":
		return state == "running"
	case "unpause":
		return state == "paused"
	default:
		return false
	}
}

func (c *Collector) Action(ctx context.Context, id, action string) string {
	if !containerID.MatchString(id) {
		return "missing"
	}
	switch action {
	case "start", "stop", "restart", "pause", "unpause":
	default:
		return "state_conflict"
	}
	info, err := c.docker.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	if err != nil {
		return dockerResult(ctx, err)
	}
	if info.Container.ID != id || info.Container.State == nil {
		return "missing"
	}
	if !actionAllowed(action, string(info.Container.State.Status)) {
		return "state_conflict"
	}
	// Leave time to observe Docker's response after the grace period.
	stopGrace := 8
	if deadline, ok := ctx.Deadline(); ok {
		stopGrace = max(1, min(stopGrace, int(time.Until(deadline).Seconds())-2))
	}
	if err := ctx.Err(); err != nil {
		return "not_started"
	}
	switch action {
	case "start":
		_, err = c.docker.ContainerStart(ctx, id, client.ContainerStartOptions{})
	case "stop":
		_, err = c.docker.ContainerStop(ctx, id, client.ContainerStopOptions{Timeout: &stopGrace})
	case "restart":
		_, err = c.docker.ContainerRestart(ctx, id, client.ContainerRestartOptions{Timeout: &stopGrace})
	case "pause":
		_, err = c.docker.ContainerPause(ctx, id, client.ContainerPauseOptions{})
	case "unpause":
		_, err = c.docker.ContainerUnpause(ctx, id, client.ContainerUnpauseOptions{})
	}
	result := dockerResult(ctx, err)
	if result == "docker_error" && (client.IsErrConnectionFailed(err) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errdefs.IsUnavailable(err)) {
		return "timeout"
	}
	return result
}

func (c *Collector) Logs(ctx context.Context, id string, options LogOptions, emit func(LogEntry) error) string {
	if !containerID.MatchString(id) {
		return "missing"
	}
	info, err := c.docker.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	if err != nil {
		return dockerResult(ctx, err)
	}
	if info.Container.ID != id || info.Container.Config == nil {
		return "missing"
	}
	if options.Tail < 1 || options.Tail > 2000 || options.ReadLimit < 1 {
		return "docker_error"
	}
	stream, err := c.docker.ContainerLogs(ctx, id, client.ContainerLogsOptions{
		ShowStdout: true, ShowStderr: true, Timestamps: true, Follow: options.Follow,
		Since: options.Since, Until: options.Until, Tail: strconv.Itoa(options.Tail),
	})
	if err != nil {
		return dockerResult(ctx, err)
	}
	defer stream.Close()
	reader := &io.LimitedReader{R: stream, N: options.ReadLimit}
	err = readDockerLogs(reader, info.Container.Config.Tty, func(entry LogEntry) error {
		if reader.N == 0 {
			return errLogLimit
		}
		return emit(entry)
	})
	if errors.Is(err, errLogLimit) || reader.N == 0 {
		return "limit"
	}
	return dockerResult(ctx, err)
}

func readDockerLogs(input io.Reader, tty bool, emit func(LogEntry) error) error {
	if tty {
		return readLogLines(bufio.NewReaderSize(input, LogLineLimit), "stdout", emit)
	}
	reader := bufio.NewReaderSize(input, LogLineLimit)
	var header [8]byte
	for {
		_, err := io.ReadFull(reader, header[:])
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		var stream string
		switch header[0] {
		case 1:
			stream = "stdout"
		case 2:
			stream = "stderr"
		default:
			return errors.New("invalid Docker log stream")
		}
		frame := &io.LimitedReader{R: reader, N: int64(binary.BigEndian.Uint32(header[4:]))}
		if err := readLogLines(bufio.NewReaderSize(frame, LogLineLimit), stream, emit); err != nil {
			return err
		}
		if frame.N != 0 {
			return io.ErrUnexpectedEOF
		}
	}
}

func readLogLines(reader *bufio.Reader, stream string, emit func(LogEntry) error) error {
	for {
		raw, err := reader.ReadSlice('\n')
		switch err {
		case nil, io.EOF:
			if len(raw) != 0 {
				if err := emit(parseLogLine(raw, stream)); err != nil {
					return err
				}
			}
			if err == io.EOF {
				return nil
			}
		case bufio.ErrBufferFull:
			// A single oversized line ends the excerpt. Avoid emitting a
			// partial credential or scanning arbitrarily large Docker frames.
			return errLogLimit
		default:
			return err
		}
	}
}

func parseLogLine(raw []byte, stream string) LogEntry {
	line := strings.TrimSuffix(strings.TrimSuffix(string(raw), "\n"), "\r")
	entry := LogEntry{Stream: stream, Text: line}
	if prefix, text, found := strings.Cut(line, " "); found {
		if timestamp, err := time.Parse(time.RFC3339Nano, prefix); err == nil {
			utc := timestamp.UTC()
			entry.Time, entry.Text = &utc, text
		}
	}
	entry.Text = strings.ToValidUTF8(entry.Text, "?")
	return entry
}
