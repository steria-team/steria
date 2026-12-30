package pictures

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// quota limits how many times a day (UTC) something paid may start. The count
// is in a file: a restart must not lift the limit. The owner holds a mutex.
type quota struct {
	file    string
	perDay  int
	day     string
	started int
}

func newQuota(dir string, perDay int) (*quota, error) {
	quota := &quota{file: filepath.Join(dir, "day.txt"), perDay: perDay}
	saved, err := os.ReadFile(quota.file)
	if errors.Is(err, fs.ErrNotExist) {
		return quota, nil
	}
	if err != nil {
		return nil, err
	}
	if _, err := fmt.Sscan(string(saved), &quota.day, &quota.started); err != nil {
		return nil, fmt.Errorf("%s: %w", quota.file, err)
	}
	return quota, nil
}

// take returns false when the day has no more starts.
func (quota *quota) take(today string) (bool, error) {
	if quota.day != today {
		quota.day, quota.started = today, 0
	}
	if quota.started >= quota.perDay {
		return false, nil
	}
	if err := write(quota.file, fmt.Appendf(nil, "%s %d\n", quota.day, quota.started+1)); err != nil {
		return false, err
	}
	quota.started++
	return true, nil
}
