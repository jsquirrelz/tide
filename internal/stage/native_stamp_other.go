//go:build !darwin && !linux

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
	"time"
)

// Elsewhere a file has no stamp, so nothing native is cached: every read goes
// to disk.
func stampOf(os.FileInfo) (nativeStamp, bool) { return nativeStamp{}, false }

const nativeNoFollow = 0

func nativeSettleWindowFor(string) time.Duration { return nativeSettleWindow }
