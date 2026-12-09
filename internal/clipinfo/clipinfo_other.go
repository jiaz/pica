//go:build !darwin

package clipinfo

func read(string) (Info, error) { return Info{}, ErrUnreadable }
