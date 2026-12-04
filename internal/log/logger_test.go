package log

import (
	"fmt"
	"io"
	"os"
	"reflect"
	"testing"
)

func resetLoggerState(t *testing.T) {
	t.Helper()
	mu.Lock()
	previousLogger, previousCustom, previousBuffer := logger, isCustom, buffer
	logger, isCustom, buffer = Null, false, nil
	mu.Unlock()
	t.Cleanup(func() {
		mu.Lock()
		logger, isCustom, buffer = previousLogger, previousCustom, previousBuffer
		mu.Unlock()
	})
}

func TestSetLoggerReplaysBufferedMessagesAndCapsBuffer(t *testing.T) {
	resetLoggerState(t)

	for i := range 105 {
		Log(fmt.Sprintf("message-%03d", i))
	}
	if got := len(buffer); got != 100 {
		t.Fatalf("buffer length = %d, want 100", got)
	}

	var got []string
	SetLogger(func(message string) { got = append(got, message) })
	want := make([]string, 100)
	for i := range want {
		want[i] = fmt.Sprintf("message-%03d", i+5)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("replayed messages = %v, want %v", got, want)
	}
	if buffer != nil {
		t.Fatalf("buffer after replay = %v, want nil", buffer)
	}
	if !isCustom {
		t.Fatal("isCustom is false after setting a custom logger")
	}

	SetLogger(nil)
	if GetLogger() == nil {
		t.Fatal("GetLogger() returned nil")
	}
	Logf("formatted %s", "message")
	if got := got[len(got)-1]; got != "formatted message" {
		t.Errorf("Logf() logged %q, want %q", got, "formatted message")
	}
}

func TestStdoutStderrAndNull(t *testing.T) {
	capture := func(t *testing.T, destination **os.File, write func(string)) string {
		t.Helper()
		read, output, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		original := *destination
		*destination = output
		t.Cleanup(func() { *destination = original })
		write("captured")
		if err := output.Close(); err != nil {
			t.Fatal(err)
		}
		result, err := io.ReadAll(read)
		if err != nil {
			t.Fatal(err)
		}
		if err := read.Close(); err != nil {
			t.Fatal(err)
		}
		return string(result)
	}

	if got := capture(t, &os.Stdout, Stdout); got != "captured\n" {
		t.Errorf("Stdout output = %q, want %q", got, "captured\n")
	}
	if got := capture(t, &os.Stderr, Stderr); got != "captured\n" {
		t.Errorf("Stderr output = %q, want %q", got, "captured\n")
	}
	Null("discarded")
}
