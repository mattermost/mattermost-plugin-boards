// Copyright (c) 2020-present Mattermost, Inc. All Rights Reserved.
// See LICENSE.txt for license information.

package model

import "sync/atomic"

var legacyMode atomic.Bool

// SetLegacyMode records whether the plugin runs in Legacy Mode.
func SetLegacyMode(enabled bool) {
	legacyMode.Store(enabled)
}

// IsLegacyMode reports whether the plugin runs in Legacy Mode.
func IsLegacyMode() bool {
	return legacyMode.Load()
}
