package sessions

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/google/uuid"
)

const (
	CurrentTranscriptVersion = "1.0"
)

var (
	maxContentSize = 1024 * 2
)

// TranscriptWriter appends messages to a .jsonl file
type TranscriptWriter struct {
	file   *os.File
	buf    *bufio.Writer
	mu     sync.Mutex
	path   string
	closed bool
}

// OpenTranscript opens/creates a transcript file and returns a TranscriptWriter
func OpenTranscript(path string) (*TranscriptWriter, error) {
	// Ensure directory exists
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create directory: %w", err)
	}

	// Open file for appending, create if not exists
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0644)
	if err != nil {
		return nil, fmt.Errorf("failed to open transcript: %w", err)
	}

	// Check if file is empty (new file)
	stat, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, fmt.Errorf("failed to stat transcript: %w", err)
	}

	tw := &TranscriptWriter{
		file: file,
		buf:  bufio.NewWriter(file),
		path: path,
	}

	// If new file, write header
	if stat.Size() == 0 {
		header := &TranscriptHeader{
			Type:      "session",
			Version:   CurrentTranscriptVersion,
			Timestamp: 0,
		}
		headerData, err := json.Marshal(header)
		if err != nil {
			file.Close()
			return nil, fmt.Errorf("failed to marshal header: %w", err)
		}
		if _, err := tw.buf.Write(headerData); err != nil {
			file.Close()
			return nil, fmt.Errorf("failed to write header: %w", err)
		}
		if err := tw.buf.WriteByte('\n'); err != nil {
			file.Close()
			return nil, fmt.Errorf("failed to write newline: %w", err)
		}
	}

	return tw, nil
}

// Append adds a message to the transcript (one line per message)
func (tw *TranscriptWriter) Append(msg *TranscriptMessage) (string, error) {
	if tw.closed {
		return "", fmt.Errorf("transcript writer is closed")
	}

	tw.mu.Lock()
	defer tw.mu.Unlock()

	// Generate ID if not set
	if msg.ID == "" {
		msg.ID = uuid.New().String()
	}

	data, err := json.Marshal(msg)
	if err != nil {
		return "", fmt.Errorf("failed to marshal message: %w", err)
	}

	if _, err := tw.buf.Write(data); err != nil {
		return "", fmt.Errorf("failed to write message: %w", err)
	}
	if err := tw.buf.WriteByte('\n'); err != nil {
		return "", fmt.Errorf("failed to write newline: %w", err)
	}

	if err := tw.buf.Flush(); err != nil {
		return "", fmt.Errorf("failed to flush: %w", err)
	}

	return msg.ID, nil
}

// AppendBatch appends multiple messages
func (tw *TranscriptWriter) AppendBatch(msgs []*TranscriptMessage) ([]string, error) {
	if tw.closed {
		return nil, fmt.Errorf("transcript writer is closed")
	}

	tw.mu.Lock()
	defer tw.mu.Unlock()

	ids := make([]string, 0, len(msgs))
	for _, msg := range msgs {
		if msg.ID == "" {
			msg.ID = uuid.New().String()
		}
		data, err := json.Marshal(msg)
		if err != nil {
			return ids, fmt.Errorf("failed to marshal message: %w", err)
		}
		if _, err := tw.buf.Write(data); err != nil {
			return ids, fmt.Errorf("failed to write message: %w", err)
		}
		if err := tw.buf.WriteByte('\n'); err != nil {
			return ids, fmt.Errorf("failed to write newline: %w", err)
		}
		ids = append(ids, msg.ID)
	}

	if err := tw.buf.Flush(); err != nil {
		return ids, fmt.Errorf("failed to flush: %w", err)
	}

	return ids, nil
}

// Close closes the writer
func (tw *TranscriptWriter) Close() error {
	if tw.closed {
		return nil
	}
	tw.closed = true
	tw.mu.Lock()
	defer tw.mu.Unlock()
	if err := tw.buf.Flush(); err != nil {
		return err
	}
	return tw.file.Close()
}

// WriteHeader writes or updates the transcript header
func (tw *TranscriptWriter) WriteHeader(header *TranscriptHeader) error {
	if tw.closed {
		return fmt.Errorf("transcript writer is closed")
	}

	tw.mu.Lock()
	defer tw.mu.Unlock()

	// Seek to beginning to overwrite header
	if _, err := tw.file.Seek(0, 0); err != nil {
		return fmt.Errorf("failed to seek: %w", err)
	}

	headerData, err := json.Marshal(header)
	if err != nil {
		return fmt.Errorf("failed to marshal header: %w", err)
	}

	// Write header (overwrites existing)
	if _, err := tw.buf.Write(headerData); err != nil {
		return fmt.Errorf("failed to write header: %w", err)
	}
	if err := tw.buf.WriteByte('\n'); err != nil {
		return fmt.Errorf("failed to write newline: %w", err)
	}
	if err := tw.buf.Flush(); err != nil {
		return fmt.Errorf("failed to flush: %w", err)
	}

	return nil
}

// WriteTranscript writes all messages to a .jsonl file, replacing existing content
func WriteTranscript(path string, msgs []*TranscriptMessage) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("failed to create directory: %w", err)
	}

	tmpPath := path + ".tmp"
	file, err := os.Create(tmpPath)
	if err != nil {
		return fmt.Errorf("failed to create temp transcript: %w", err)
	}

	buf := bufio.NewWriter(file)

	header := &TranscriptHeader{
		Type:      "session",
		Version:   CurrentTranscriptVersion,
		Timestamp: 0,
	}
	headerData, err := json.Marshal(header)
	if err != nil {
		file.Close()
		return fmt.Errorf("failed to marshal header: %w", err)
	}
	if _, err := buf.Write(headerData); err != nil {
		file.Close()
		return fmt.Errorf("failed to write header: %w", err)
	}
	if err := buf.WriteByte('\n'); err != nil {
		file.Close()
		return fmt.Errorf("failed to write newline: %w", err)
	}

	for _, msg := range msgs {
		data, err := json.Marshal(msg)
		if err != nil {
			file.Close()
			return fmt.Errorf("failed to marshal message: %w", err)
		}
		if _, err := buf.Write(data); err != nil {
			file.Close()
			return fmt.Errorf("failed to write message: %w", err)
		}
		if err := buf.WriteByte('\n'); err != nil {
			file.Close()
			return fmt.Errorf("failed to write newline: %w", err)
		}
	}

	if err := buf.Flush(); err != nil {
		file.Close()
		return fmt.Errorf("failed to flush: %w", err)
	}

	if err := file.Close(); err != nil {
		return fmt.Errorf("failed to close temp file: %w", err)
	}

	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("failed to rename temp file: %w", err)
	}

	return nil
}

// ReadTranscript reads all messages from a .jsonl file
func ReadTranscript(path string) ([]*TranscriptMessage, error) {
	file, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return []*TranscriptMessage{}, nil
		}
		return nil, fmt.Errorf("failed to open transcript: %w", err)
	}
	defer file.Close()

	var messages []*TranscriptMessage
	reader := bufio.NewReader(file)
	lineNum := 0
	for {
		lineNum++
		line, err := reader.ReadBytes('\n')
		if err != nil && err != io.EOF {
			return nil, fmt.Errorf("failed to read transcript line %d: %w", lineNum, err)
		}
		line = bytes.TrimRight(line, "\n")
		if len(line) == 0 {
			if err == io.EOF {
				break
			}
			continue
		}

		// First line is header
		if lineNum == 1 {
			var header TranscriptHeader
			if err := json.Unmarshal(line, &header); err != nil {
				return nil, fmt.Errorf("failed to parse header at line %d: %w", lineNum, err)
			}
			if err == io.EOF {
				break
			}
			continue
		}

		var msg TranscriptMessage
		if err := json.Unmarshal(line, &msg); err != nil {
			fmt.Printf("Skip malformed lines at line %d: %v\n", lineNum, err)
			// Skip malformed lines
			continue
		}
		messages = append(messages, &msg)
	}

	return messages, nil
}
