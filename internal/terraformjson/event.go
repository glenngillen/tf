// SPDX-License-Identifier: GPL-3.0-only

package terraformjson

import (
	"encoding/json"
	"fmt"
	"io"
)

type Event struct {
	Level     string          `json:"@level"`
	Message   string          `json:"@message"`
	Module    string          `json:"@module"`
	Type      string          `json:"type"`
	UIVersion string          `json:"ui"`
	Change    *Change         `json:"change,omitempty"`
	Hook      *Hook           `json:"hook,omitempty"`
	Raw       json.RawMessage `json:"-"`
}

type Resource struct {
	Address         string `json:"addr"`
	Module          string `json:"module"`
	Resource        string `json:"resource"`
	ImpliedProvider string `json:"implied_provider"`
	Type            string `json:"resource_type"`
	Name            string `json:"resource_name"`
	Key             any    `json:"resource_key"`
}

type Change struct {
	Resource Resource `json:"resource"`
	Action   string   `json:"action"`
}

type Hook struct {
	Resource       Resource `json:"resource"`
	Action         string   `json:"action"`
	ElapsedSeconds int      `json:"elapsed_seconds"`
}

func Decode(r io.Reader, receive func(Event) error) error {
	decoder := json.NewDecoder(r)
	for {
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil {
			if err == io.EOF {
				return nil
			}
			return fmt.Errorf("decode engine JSON event: %w", err)
		}
		var event Event
		if err := json.Unmarshal(raw, &event); err != nil {
			return fmt.Errorf("decode engine JSON event: %w", err)
		}
		event.Raw = raw
		if err := receive(event); err != nil {
			return err
		}
	}
}
