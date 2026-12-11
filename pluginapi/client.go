package pluginapi

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sync"
)

type Client struct {
	reader          *bufio.Reader
	writer          io.Writer
	mu              sync.Mutex
	nextID          int
	maxMessageBytes int
}

func writeJSONLine(w io.Writer, v any, maxMessageBytes int) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if len(b) > maxMessageBytes {
		return fmt.Errorf("message too large")
	}
	_, err = w.Write(append(b, '\n'))
	return err
}

func readJSONLine(r *bufio.Reader, v any, maxMessageBytes int) error {
	line, err := r.ReadBytes('\n')
	if err != nil {
		return err
	}
	if len(line) > maxMessageBytes {
		return fmt.Errorf("message too large")
	}
	return json.Unmarshal(line, v)
}

func (c *Client) write(v any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return writeJSONLine(c.writer, v, c.maxMessageBytes)
}

func (c *Client) Log(level, message string) {
	_ = c.write(LogMessage{Type: "log", Level: level, Message: message})
}

func (c *Client) DoJSON(params HTTPJSONParams) (*HTTPJSONResult, *CapabilityError, error) {
	c.nextID++
	id := c.nextID
	if err := c.write(CapabilityRequest{Type: "capability_request", ID: id, Capability: "http_json", Params: params}); err != nil {
		return nil, nil, err
	}
	var resp CapabilityResponse
	if err := readJSONLine(c.reader, &resp, c.maxMessageBytes); err != nil {
		return nil, nil, err
	}
	if resp.Type != "capability_response" || resp.ID != id {
		return nil, nil, fmt.Errorf("unexpected capability response")
	}
	if !resp.OK {
		if resp.Error == nil {
			resp.Error = &CapabilityError{Kind: "internal", Message: "host error"}
		}
		return nil, resp.Error, nil
	}
	if resp.Result == nil {
		return nil, nil, fmt.Errorf("capability response missing result")
	}
	return resp.Result, nil, nil
}

func Main(handler func(RunMessage, *Client) ResultMessage) {
	reader := bufio.NewReader(os.Stdin)
	var run RunMessage
	limits := RuntimeLimitsFromEnv()
	if err := readJSONLine(reader, &run, limits.MaxMessageBytes); err != nil {
		fmt.Fprintf(os.Stderr, "read run: %v\n", err)
		os.Exit(2)
	}
	if run.Limits.MaxMessageBytes > 0 {
		limits.MaxMessageBytes = run.Limits.MaxMessageBytes
	}
	client := &Client{reader: reader, writer: os.Stdout, maxMessageBytes: limits.MaxMessageBytes}
	result := handler(run, client)
	result.Type = "result"
	if err := writeJSONLine(os.Stdout, result, client.maxMessageBytes); err != nil {
		fmt.Fprintf(os.Stderr, "write result: %v\n", err)
		os.Exit(2)
	}
}
