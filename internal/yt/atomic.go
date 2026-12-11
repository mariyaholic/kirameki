package yt

import (
	"errors"
	"os"
	"path/filepath"
)

func writeAtomic(path, temp string, data []byte) error {
	var file *os.File
	var err error
	if temp == "" {
		file, err = os.CreateTemp(filepath.Dir(path), ".thumb-*.tmp")
	} else {
		if err := os.Remove(temp); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		file, err = os.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	}
	if err != nil {
		return err
	}
	temp = file.Name()
	defer os.Remove(temp)
	_, err = file.Write(data)
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return replaceFile(temp, path)
}
