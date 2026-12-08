// Copyright (c) 2020-present Mattermost, Inc. All Rights Reserved.
// See LICENSE.txt for license information.

package plugindelivery

import (
	"testing"

	"github.com/mattermost/mattermost-plugin-boards/server/model"

	"github.com/stretchr/testify/require"
)

func TestFormatMessage(t *testing.T) {
	testCases := []struct {
		name      string
		blockType model.BlockType
		legacy    bool
		expected  string
	}{
		{"comment", model.TypeComment, false, "@alice mentioned you in a comment on the card [Card](card-link) in board [Board](board-link)\n> extract"},
		{"comment legacy", model.TypeComment, true, "@alice mentioned you in a comment on the card [Card](card-link) in legacy board [Board](board-link)\n> extract"},
		{"description", model.TypeText, false, "@alice mentioned you in the card [Card](card-link) in board [Board](board-link)\n> extract"},
		{"description legacy", model.TypeText, true, "@alice mentioned you in the card [Card](card-link) in legacy board [Board](board-link)\n> extract"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			model.SetLegacyMode(tc.legacy)
			t.Cleanup(func() { model.SetLegacyMode(false) })

			block := &model.Block{Type: tc.blockType}
			msg := formatMessage("alice", "extract", "Card", "card-link", block, "board-link", "Board")
			require.Equal(t, tc.expected, msg)
		})
	}
}
