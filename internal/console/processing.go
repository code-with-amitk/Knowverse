package console

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"mime"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type canonicalOutput struct {
	Schema   string `json:"schema"`
	Text     string `json:"text"`
	Content  string `json:"content"`
	Sections []struct {
		Text    string `json:"text"`
		Content string `json:"content"`
	} `json:"sections"`
	Tables []struct {
		Headers []string `json:"headers"`
		Rows    [][]any  `json:"rows"`
	} `json:"tables"`
	Figures []struct {
		Text string `json:"text"`
	} `json:"figures"`
	Citations []struct {
		Text string `json:"text"`
	} `json:"citations"`
	Chunks []struct {
		Text string `json:"text"`
	} `json:"chunks"`
}

type boundedBuffer struct {
	bytes.Buffer
	limit int
}

func (b *boundedBuffer) Write(value []byte) (int, error) {
	if b.Len()+len(value) > b.limit {
		return 0, errors.New("document processor output exceeds the configured limit")
	}
	return b.Buffer.Write(value)
}

func processWithWorker(ctx context.Context, filename string, content []byte, sourceID, artifactID string) (string, bool, error) {

	command := strings.TrimSpace(os.Getenv("KNOWVERSE_PROCESSING_COMMAND"))
	if command == "" {
		command = "knowverse-document-processing"
	}

	// searches for an executable named file in the directories named by the PATH
	executable, err := exec.LookPath(command)
	if err != nil {
		return "", false, nil
	}

	extension := filepath.Ext(filepath.Base(filename))
	temp, err := os.CreateTemp("", "knowverse-processing-*"+extension)
	if err != nil {
		return "", true, fmt.Errorf("create temporary processing file: %w", err)
	}
	tempPath := temp.Name()

	defer func() {
		if err := os.Remove(tempPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("remove temporary processing file: %v", err)
		}
	}()

	if _, err := temp.Write(content); err != nil {
		_ = temp.Close()
		return "", true, fmt.Errorf("write temporary processing file: %w", err)
	}
	if err := temp.Close(); err != nil {
		return "", true, fmt.Errorf("close temporary processing file: %w", err)
	}

	mediaType := mimeTypeFor(filename)
	sourceMetadata, err := json.Marshal(map[string]string{"filename": filepath.Base(filename)})
	if err != nil {
		return "", true, fmt.Errorf("encode source metadata: %w", err)
	}
	args := []string{
		tempPath, "--source-id", sourceID, "--artifact-id", artifactID,
		"--source-metadata-json", string(sourceMetadata),
	}
	if mediaType != "" {
		args = append(args, "--media-type", mediaType)
	}
	processingContext, cancel := context.WithTimeout(ctx, 45*time.Second)

	defer cancel()

	cmd := exec.CommandContext(processingContext, executable, args...)
	stdout := &boundedBuffer{limit: 20 << 20}
	stderr := &boundedBuffer{limit: 8 << 10}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		message := strings.TrimSpace(stderr.String())
		if len(message) > 2048 {
			message = message[:2048]
		}
		if message == "" {
			return "", true, fmt.Errorf("document processing failed: %w", err)
		}
		return "", true, fmt.Errorf("document processing failed: %s", message)
	}
	text, err := canonicalText(stdout.Bytes())
	if err != nil {
		return "", true, err
	}
	return text, true, nil
}

func canonicalText(data []byte) (string, error) {
	var output canonicalOutput
	if err := json.Unmarshal(data, &output); err != nil {
		return "", fmt.Errorf("document processor returned invalid canonical JSON: %w", err)
	}
	text := strings.TrimSpace(output.Text)
	if text == "" {
		text = strings.TrimSpace(output.Content)
	}
	if text == "" && len(output.Sections) > 0 {
		parts := make([]string, 0, len(output.Sections))
		for _, section := range output.Sections {
			part := strings.TrimSpace(section.Text)
			if part == "" {
				part = strings.TrimSpace(section.Content)
			}
			if part != "" {
				parts = append(parts, part)
			}
		}
		text = strings.Join(parts, "\n\n")
	}
	if text == "" && len(output.Tables) > 0 {
		parts := make([]string, 0)
		for _, table := range output.Tables {
			if len(table.Headers) > 0 {
				parts = append(parts, strings.Join(table.Headers, " | "))
			}
			for _, row := range table.Rows {
				cells := make([]string, len(row))
				for index, cell := range row {
					cells[index] = fmt.Sprint(cell)
				}
				parts = append(parts, strings.Join(cells, " | "))
			}
		}
		text = strings.Join(parts, "\n")
	}
	if text == "" {
		parts := make([]string, 0, len(output.Figures)+len(output.Citations)+len(output.Chunks))
		for _, figure := range output.Figures {
			if value := strings.TrimSpace(figure.Text); value != "" {
				parts = append(parts, value)
			}
		}
		for _, citation := range output.Citations {
			if value := strings.TrimSpace(citation.Text); value != "" {
				parts = append(parts, value)
			}
		}
		for _, chunk := range output.Chunks {
			if value := strings.TrimSpace(chunk.Text); value != "" {
				parts = append(parts, value)
			}
		}
		text = strings.Join(parts, "\n\n")
	}
	if text == "" {
		return "", errors.New("document processor returned no indexable text")
	}
	return text, nil
}

func mimeTypeFor(filename string) string {
	return mime.TypeByExtension(filepath.Ext(filename))
}
