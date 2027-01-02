// Copyright (c) 2020-present Mattermost, Inc. All Rights Reserved.
// See LICENSE.txt for license information.

package boards

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	mm_model "github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/shared/mlog"

	"github.com/mattermost/mattermost-plugin-boards/server/model"
)

func TestGenerateSupportData(t *testing.T) {
	setup := func(t *testing.T) (*TestHelperMockStore, *BoardsApp) {
		th, tearDown := SetupTestHelperMockStore(t)
		t.Cleanup(tearDown)

		th.Store.EXPECT().GetBoardCount(true).Return(int64(10), nil)
		th.Store.EXPECT().GetBoardCount(false).Return(int64(8), nil)
		th.Store.EXPECT().GetCardsCount().Return(int64(100), nil)
		th.Store.EXPECT().GetUsedCardsCount().Return(int64(80), nil)

		logger, _ := mlog.NewLogger()
		return th, &BoardsApp{
			server:   th.Server,
			logger:   logger,
			manifest: &mm_model.Manifest{Id: "focalboard", Version: "1.2.3"},
		}
	}

	t.Run("includes content and user counts", func(t *testing.T) {
		th, b := setup(t)
		th.Store.EXPECT().GetBoardMemberUserCount().Return(int64(50), nil)
		th.Store.EXPECT().GetBoardsActiveUsers().Return(&model.BoardsActiveUsers{Daily: 0, Weekly: 20, Monthly: 30}, nil)

		files, err := b.GenerateSupportData(nil)
		require.NoError(t, err)
		require.Len(t, files, 1)
		require.Equal(t, "focalboard/diagnostics.yaml", files[0].Filename)
		require.Equal(t, `version: 1.2.3
total_boards: 10
active_boards: 8
total_cards: 100
active_cards: 80
board_members: 50
daily_active_users: 0
weekly_active_users: 20
monthly_active_users: 30
`, string(files[0].Body))
	})

	t.Run("leaves out user counts that fail to load", func(t *testing.T) {
		th, b := setup(t)
		th.Store.EXPECT().GetBoardMemberUserCount().Return(int64(0), context.DeadlineExceeded)
		th.Store.EXPECT().GetBoardsActiveUsers().Return(nil, context.DeadlineExceeded)

		files, err := b.GenerateSupportData(nil)
		require.NoError(t, err)
		require.Len(t, files, 1)
		require.Equal(t, `version: 1.2.3
total_boards: 10
active_boards: 8
total_cards: 100
active_cards: 80
`, string(files[0].Body))
	})
}
