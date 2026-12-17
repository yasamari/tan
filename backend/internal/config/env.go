package config

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

type trimmedString string

func (s *trimmedString) Decode(value string) error {
	*s = trimmedString(strings.TrimSpace(value))
	return nil
}

type commaSeparatedStrings []string

func (s *commaSeparatedStrings) Decode(value string) error {
	raw := strings.TrimSpace(value)
	if raw == "" {
		*s = nil
		return nil
	}
	var out []string
	for part := range strings.SplitSeq(raw, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	*s = out
	return nil
}

type optionalBool struct {
	value *bool
}

func (b *optionalBool) Decode(value string) error {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		b.value = nil
		return nil
	}
	parsed, err := strconv.ParseBool(trimmed)
	if err != nil {
		return err
	}
	b.value = &parsed
	return nil
}

type positiveInt int

func (n *positiveInt) Decode(value string) error {
	parsed, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return err
	}
	if parsed < 1 {
		return errors.New("must be at least 1")
	}
	*n = positiveInt(parsed)
	return nil
}

type nonNegativeInt int

func (n *nonNegativeInt) Decode(value string) error {
	parsed, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return err
	}
	if parsed < 0 {
		return errors.New("must be non-negative")
	}
	*n = nonNegativeInt(parsed)
	return nil
}

type positiveInt64 int64

func (n *positiveInt64) Decode(value string) error {
	parsed, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	if err != nil {
		return err
	}
	if parsed <= 0 {
		return errors.New("must be positive")
	}
	*n = positiveInt64(parsed)
	return nil
}

type portNumber int

func (p *portNumber) Decode(value string) error {
	parsed, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return err
	}
	if err := validatePort(parsed); err != nil {
		return err
	}
	*p = portNumber(parsed)
	return nil
}

type positiveDuration time.Duration

func (d *positiveDuration) Decode(value string) error {
	parsed, err := time.ParseDuration(strings.TrimSpace(value))
	if err != nil {
		return err
	}
	if parsed <= 0 {
		return errors.New("must be positive")
	}
	*d = positiveDuration(parsed)
	return nil
}

type executionProvider string

func (p *executionProvider) Decode(value string) error {
	normalized := strings.ToLower(strings.TrimSpace(value))
	if normalized == "" {
		*p = ExecutionProviderAuto
		return nil
	}
	if err := validateExecutionProvider(normalized); err != nil {
		return err
	}
	*p = executionProvider(normalized)
	return nil
}

type optionalThreshold struct {
	value *float64
}

func (t *optionalThreshold) Decode(value string) error {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		t.value = nil
		return nil
	}
	parsed, err := strconv.ParseFloat(trimmed, 64)
	if err != nil {
		return err
	}
	if err := validateThreshold(parsed); err != nil {
		return err
	}
	t.value = &parsed
	return nil
}

func validatePort(port int) error {
	if port <= 0 || port > 65535 {
		return fmt.Errorf("out of range: %d (expected 1..65535)", port)
	}
	return nil
}

func validateExecutionProvider(provider string) error {
	switch provider {
	case "", ExecutionProviderAuto, ExecutionProviderCUDA, ExecutionProviderOpenVINO, ExecutionProviderCPU:
		return nil
	default:
		return fmt.Errorf("invalid execution provider %q (expected: auto, cuda, openvino, cpu)", provider)
	}
}

func validateThreshold(v float64) error {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 || v >= 1 {
		return errors.New("must be in (0, 1)")
	}
	return nil
}
