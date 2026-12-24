//go:build darwin

/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package stage

import (
	"os"
	"syscall"
	"time"
)

const nativeNoFollow = syscall.O_NOFOLLOW

func stampOf(info os.FileInfo) (nativeStamp, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return nativeStamp{}, false
	}
	return nativeStamp{dev: uint64(st.Dev), ino: st.Ino, mode: uint32(st.Mode), size: info.Size(), mtime: st.Mtimespec.Nano(), ctime: st.Ctimespec.Nano()}, true
}

// nativeSettleWindowFor is the settle window of the filesystem holding root.
func nativeSettleWindowFor(root string) time.Duration {
	var fs syscall.Statfs_t
	if err := syscall.Statfs(root, &fs); err != nil {
		return nativeSettleWindow
	}
	name := make([]byte, 0, len(fs.Fstypename))
	for _, c := range fs.Fstypename {
		if c == 0 {
			break
		}
		name = append(name, byte(c))
	}
	switch string(name) {
	case "apfs", "hfs":
		return nativeLocalSettleWindow
	}
	return nativeSettleWindow
}
