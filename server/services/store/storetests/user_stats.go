// Copyright (c) 2020-present Mattermost, Inc. All Rights Reserved.
// See LICENSE.txt for license information.

package storetests

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/mattermost/mattermost-plugin-boards/server/model"
	"github.com/mattermost/mattermost-plugin-boards/server/services/store"
	"github.com/mattermost/mattermost-plugin-boards/server/utils"
)

func StoreTestUserStatsStore(t *testing.T, setup func(t *testing.T) (store.Store, func())) {
	t.Run("GetBoardMemberUserCount", func(t *testing.T) {
		store, tearDown := setup(t)
		defer tearDown()
		testGetBoardMemberUserCount(t, store)
	})
	t.Run("GetBoardsActiveUsers", func(t *testing.T) {
		store, tearDown := setup(t)
		defer tearDown()
		testGetBoardsActiveUsers(t, store)
	})
}

func execSQL(t *testing.T, store store.Store, query string, args ...any) {
	t.Helper()
	dbStore, ok := store.(dbHandle)
	require.True(t, ok, "store must implement dbHandle interface")
	_, err := dbStore.DBHandle().Exec(query, args...)
	require.NoError(t, err)
}

func insertStatsUser(t *testing.T, store store.Store, username string) string {
	t.Helper()
	userID := utils.NewID(utils.IDTypeUser)[:26]
	insertTestUser(t, store, userID, username, username+"@example.com")
	return userID
}

func insertStatsBoard(t *testing.T, store store.Store, userID string, isTemplate bool) string {
	t.Helper()
	board, err := store.InsertBoard(&model.Board{
		ID:         utils.NewID(utils.IDTypeBoard),
		TeamID:     testTeamID,
		Type:       model.BoardTypeOpen,
		IsTemplate: isTemplate,
	}, userID)
	require.NoError(t, err)
	return board.ID
}

func testGetBoardMemberUserCount(t *testing.T, store store.Store) {
	requireCount := func(expected int64) {
		t.Helper()
		count, err := store.GetBoardMemberUserCount()
		require.NoError(t, err)
		require.Equal(t, expected, count)
	}
	addMember := func(boardID, userID string) {
		t.Helper()
		_, err := store.SaveMember(&model.BoardMember{BoardID: boardID, UserID: userID, SchemeEditor: true})
		require.NoError(t, err)
	}

	alice := insertStatsUser(t, store, "alice")
	bob := insertStatsUser(t, store, "bob")
	bot := insertStatsUser(t, store, "bot")
	execSQL(t, store, "INSERT INTO bots (userid) VALUES ($1)", bot)
	deactivated := insertStatsUser(t, store, "deactivated")
	execSQL(t, store, "UPDATE users SET deleteat = 1 WHERE id = $1", deactivated)

	board1 := insertStatsBoard(t, store, alice, false)
	board2 := insertStatsBoard(t, store, alice, false)
	template := insertStatsBoard(t, store, bob, true)
	requireCount(0)

	addMember(board1, alice)
	addMember(board2, alice)
	requireCount(1)

	addMember(board1, bot)
	addMember(board1, deactivated)
	addMember(template, bob)
	requireCount(1)

	addMember(board2, bob)
	requireCount(2)

	require.NoError(t, store.DeleteBoard(board2, alice))
	requireCount(1)
}

func testGetBoardsActiveUsers(t *testing.T, store store.Store) {
	requireUsers := func(daily, weekly, monthly int64) {
		t.Helper()
		users, err := store.GetBoardsActiveUsers()
		require.NoError(t, err)
		require.Equal(t, &model.BoardsActiveUsers{Daily: daily, Weekly: weekly, Monthly: monthly}, users)
	}
	insertCard := func(boardID, userID string) string {
		t.Helper()
		card := &model.Block{ID: utils.NewID(utils.IDTypeBlock), BoardID: boardID, ParentID: boardID, Type: model.TypeCard}
		require.NoError(t, store.InsertBlock(card, userID))
		return card.ID
	}
	age := func(table, userID string, days int) {
		t.Helper()
		updateAt := utils.GetMillisForTime(time.Now().AddDate(0, 0, -days))
		execSQL(t, store, "UPDATE test_"+table+" SET update_at = $1 WHERE modified_by = $2", updateAt, userID)
	}

	requireUsers(0, 0, 0)

	// Having an account or a board membership is not activity.
	owner := insertStatsUser(t, store, "owner")
	member := insertStatsUser(t, store, "member")
	boardID := insertStatsBoard(t, store, owner, false)
	_, err := store.SaveMember(&model.BoardMember{BoardID: boardID, UserID: member, SchemeViewer: true})
	require.NoError(t, err)
	requireUsers(1, 1, 1)

	// Several changes to both boards and cards count the user once.
	cardID := insertCard(boardID, owner)
	insertCard(boardID, owner)
	requireUsers(1, 1, 1)

	for username, days := range map[string]int{"week": 3, "month": 20, "inactive": 40} {
		userID := insertStatsUser(t, store, username)
		insertCard(boardID, userID)
		age("blocks_history", userID, days)
	}
	requireUsers(1, 2, 3)

	age("boards_history", owner, 40)
	age("blocks_history", owner, 40)
	requireUsers(0, 1, 2)

	// Editing someone else's card counts the editor, not its creator.
	title := "edited"
	require.NoError(t, store.PatchBlock(cardID, &model.BlockPatch{Title: &title}, member))
	requireUsers(1, 2, 3)

	bot := insertStatsUser(t, store, "bot")
	execSQL(t, store, "INSERT INTO bots (userid) VALUES ($1)", bot)
	insertCard(boardID, bot)
	insertCard(boardID, model.SystemUserID)
	deactivated := insertStatsUser(t, store, "deactivated")
	insertCard(boardID, deactivated)
	execSQL(t, store, "UPDATE users SET deleteat = 1 WHERE id = $1", deactivated)
	requireUsers(1, 2, 3)
}
