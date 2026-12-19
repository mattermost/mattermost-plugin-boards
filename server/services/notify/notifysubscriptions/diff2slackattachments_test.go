// Copyright (c) 2020-present Mattermost, Inc. All Rights Reserved.
// See LICENSE.txt for license information.

package notifysubscriptions

import (
	"testing"

	"github.com/mattermost/mattermost-plugin-boards/server/model"

	"github.com/mattermost/mattermost/server/public/shared/mlog"
	"github.com/stretchr/testify/require"
)

func TestDiffs2SlackAttachmentsLegacyMode(t *testing.T) {
	board := &model.Board{ID: "board1", Title: "Board"}
	card := &model.Block{ID: "card1", Type: model.TypeCard, Title: "Card"}
	changedCard := &model.Block{ID: "card1", Type: model.TypeCard, Title: "Card renamed"}
	deletedCard := &model.Block{ID: "card1", Type: model.TypeCard, Title: "Card", DeleteAt: 1}
	authors := StringMap{"u1": "alice"}

	newDiff := func(oldBlock, newBlock *model.Block) *Diff {
		return &Diff{
			Board:     board,
			Card:      card,
			Authors:   authors,
			BlockType: model.TypeCard,
			OldBlock:  oldBlock,
			NewBlock:  newBlock,
		}
	}

	testCases := []struct {
		name     string
		diff     *Diff
		legacy   bool
		expected string
	}{
		{"add", newDiff(nil, card), false, "@alice has added the card `Card`\n"},
		{"add legacy", newDiff(nil, card), true, "@alice has added the card `Card` on the legacy board `Board`\n"},
		{"modify", newDiff(card, changedCard), false, "###### @alice has modified the card `Card renamed` on the board `Board`\n"},
		{"modify legacy", newDiff(card, changedCard), true, "###### @alice has modified the card `Card renamed` on the legacy board `Board`\n"},
		{"delete", newDiff(card, deletedCard), false, "@alice has deleted the card `Card`\n"},
		{"delete legacy", newDiff(card, deletedCard), true, "@alice has deleted the card `Card` on the legacy board `Board`\n"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			model.SetLegacyMode(tc.legacy)
			t.Cleanup(func() { model.SetLegacyMode(false) })

			opts := DiffConvOpts{Language: "en", Logger: mlog.CreateConsoleTestLogger(t)}
			attachments, err := Diffs2SlackAttachments([]*Diff{tc.diff}, opts)
			require.NoError(t, err)
			require.Len(t, attachments, 1)
			require.Equal(t, tc.expected, attachments[0].Pretext)
		})
	}
}
