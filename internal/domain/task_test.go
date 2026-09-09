package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestNewTask_Valid verifies a URL yields a pending, valid task.
func TestNewTask_Valid(t *testing.T) {
	task, err := NewTask("https://example.com/a")
	require.NoError(t, err)
	require.NotNil(t, task)
	assert.Equal(t, "https://example.com/a", task.URL)
	assert.Equal(t, StatusPending, task.Status)
	assert.False(t, task.IsTerminal())
}

// TestNewTask_EmptyURL verifies an empty URL is rejected with ErrEmptyURL.
func TestNewTask_EmptyURL(t *testing.T) {
	task, err := NewTask("")
	require.ErrorIs(t, err, ErrEmptyURL)
	assert.Nil(t, task)
}

// TestTransitionTo_Allowed verifies every explicitly allowed transition.
func TestTransitionTo_Allowed(t *testing.T) {
	cases := []struct {
		from Status
		to   Status
	}{
		{StatusPending, StatusDownloading},
		{StatusDownloading, StatusPaused},
		{StatusDownloading, StatusCompleted},
		{StatusDownloading, StatusFailed},
		{StatusPaused, StatusPending},
		{StatusFailed, StatusPending},
	}
	for _, tc := range cases {
		t.Run(string(tc.from)+"->"+string(tc.to), func(t *testing.T) {
			task := &DownloadTask{ID: "x", URL: "u", Status: tc.from}
			require.NoError(t, task.TransitionTo(tc.to))
			assert.Equal(t, tc.to, task.Status)
		})
	}
}

// TestTransitionTo_Disallowed verifies a non-allowed transition is rejected.
func TestTransitionTo_Disallowed(t *testing.T) {
	task := &DownloadTask{ID: "x", URL: "u", Status: StatusPending}
	err := task.TransitionTo(StatusCompleted) // pending cannot jump to completed
	require.ErrorIs(t, err, ErrInvalidState)
	assert.Equal(t, StatusPending, task.Status)
}

// TestIsTerminal verifies completed and failed are terminal; others are not.
func TestIsTerminal(t *testing.T) {
	assert.True(t, (&DownloadTask{Status: StatusCompleted}).IsTerminal())
	assert.True(t, (&DownloadTask{Status: StatusFailed}).IsTerminal())
	assert.False(t, (&DownloadTask{Status: StatusPending}).IsTerminal())
	assert.False(t, (&DownloadTask{Status: StatusDownloading}).IsTerminal())
	assert.False(t, (&DownloadTask{Status: StatusPaused}).IsTerminal())
}
