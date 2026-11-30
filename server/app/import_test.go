// Copyright (c) 2020-present Mattermost, Inc. All Rights Reserved.
// See LICENSE.txt for license information.

package app

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/golang/mock/gomock"
	"github.com/mattermost/mattermost-plugin-boards/server/model"
	"github.com/mattermost/mattermost-plugin-boards/server/utils"
	"github.com/mattermost/mattermost/server/public/plugin/plugintest/mock"
	"github.com/mattermost/mattermost/server/v8/platform/shared/filestore/mocks"
	"github.com/stretchr/testify/require"
)

const importTestTeamID = "y5tuzz9yb3y99gmobyc4hg5wnr"

func TestApp_ImportArchive(t *testing.T) {
	th, tearDown := SetupTestHelper(t)
	defer tearDown()

	board := &model.Board{
		ID:         "d14b9df9-1f31-4732-8a64-92bc7162cd28",
		TeamID:     importTestTeamID,
		Title:      "Cross-Functional Project Plan",
		IsTemplate: false,
	}

	block := &model.Block{
		ID:       "2c1873e0-1484-407d-8b2c-3c3b5a2a9f9e",
		ParentID: board.ID,
		Type:     model.TypeView,
		BoardID:  board.ID,
	}

	babs := &model.BoardsAndBlocks{
		Boards: []*model.Board{board},
		Blocks: []*model.Block{block},
	}

	boardMember := &model.BoardMember{
		BoardID: board.ID,
		UserID:  "user",
	}

	t.Run("import asana archive", func(t *testing.T) {
		r := bytes.NewReader([]byte(asana))
		opts := model.ImportArchiveOptions{
			TeamID:     "y5tuzz9yb3y99gmobyc4hg5wnr",
			ModifiedBy: "user",
		}

		th.expectBoardImportPermissions("user", opts.TeamID, model.BoardTypePrivate)

		th.Store.EXPECT().CreateBoardsAndBlocks(gomock.AssignableToTypeOf(&model.BoardsAndBlocks{}), "user").Return(babs, nil)
		th.Store.EXPECT().GetBlock(gomock.Any()).Return(nil, model.NewErrNotFound("block")).AnyTimes()
		th.Store.EXPECT().GetBlockHistory(gomock.Any(), gomock.Any()).Return([]*model.Block{}, nil).AnyTimes()
		th.Store.EXPECT().GetMembersForBoard(board.ID).AnyTimes().Return([]*model.BoardMember{boardMember}, nil)
		th.Store.EXPECT().GetBoard(board.ID).Return(board, nil)
		th.Store.EXPECT().GetMemberForBoard(board.ID, "user").Return(boardMember, nil)
		th.Store.EXPECT().GetUserCategoryBoards("user", opts.TeamID).Return([]model.CategoryBoards{
			{
				Category: model.Category{
					Type: "default",
					Name: "Boards",
					ID:   "boards_category_id",
				},
			},
		}, nil)
		th.Store.EXPECT().GetUserCategoryBoards("user", opts.TeamID)
		th.Store.EXPECT().CreateCategory(utils.Anything).Return(nil)
		th.Store.EXPECT().GetCategory(utils.Anything).Return(&model.Category{
			ID:   "boards_category_id",
			Name: "Boards",
		}, nil)
		th.Store.EXPECT().GetBoardsForUserAndTeam("user", opts.TeamID, false).Return([]*model.Board{}, nil)
		th.Store.EXPECT().GetMembersForUser("user").Return([]*model.BoardMember{}, nil)
		th.Store.EXPECT().AddUpdateCategoryBoard("user", utils.Anything, utils.Anything).Return(nil)

		err := th.App.ImportArchive(r, opts)
		require.NoError(t, err, "import archive should not fail")
	})

	t.Run("import board archive", func(t *testing.T) {
		r := bytes.NewReader([]byte(boardArchive))
		opts := model.ImportArchiveOptions{
			TeamID:     importTestTeamID,
			ModifiedBy: "f1tydgc697fcbp8ampr6881jea",
		}

		th.expectBoardImportPermissions(opts.ModifiedBy, opts.TeamID, model.BoardTypePrivate)

		bm1 := &model.BoardMember{
			BoardID: board.ID,
			UserID:  "f1tydgc697fcbp8ampr6881jea",
		}

		bm2 := &model.BoardMember{
			BoardID: board.ID,
			UserID:  "hxxzooc3ff8cubsgtcmpn8733e",
		}

		bm3 := &model.BoardMember{
			BoardID: board.ID,
			UserID:  "nto73edn5ir6ifimo5a53y1dwa",
		}

		user1 := &model.User{
			ID: "f1tydgc697fcbp8ampr6881jea",
		}

		user2 := &model.User{
			ID: "hxxzooc3ff8cubsgtcmpn8733e",
		}

		user3 := &model.User{
			ID: "nto73edn5ir6ifimo5a53y1dwa",
		}

		th.Store.EXPECT().CreateBoardsAndBlocks(gomock.AssignableToTypeOf(&model.BoardsAndBlocks{}), "f1tydgc697fcbp8ampr6881jea").Return(babs, nil)
		th.Store.EXPECT().GetMembersForBoard(board.ID).AnyTimes().Return([]*model.BoardMember{bm1, bm2, bm3}, nil)
		th.Store.EXPECT().GetUserCategoryBoards("f1tydgc697fcbp8ampr6881jea", importTestTeamID).Return([]model.CategoryBoards{}, nil)
		th.Store.EXPECT().GetUserCategoryBoards("f1tydgc697fcbp8ampr6881jea", importTestTeamID).Return([]model.CategoryBoards{
			{
				Category: model.Category{
					ID:   "boards_category_id",
					Name: "Boards",
					Type: model.CategoryTypeSystem,
				},
			},
		}, nil)
		th.Store.EXPECT().CreateCategory(utils.Anything).Return(nil)
		th.Store.EXPECT().GetCategory(utils.Anything).Return(&model.Category{
			ID:   "boards_category_id",
			Name: "Boards",
		}, nil)
		th.Store.EXPECT().GetMembersForUser("f1tydgc697fcbp8ampr6881jea").Return([]*model.BoardMember{}, nil)
		th.Store.EXPECT().GetBoardsForUserAndTeam("f1tydgc697fcbp8ampr6881jea", importTestTeamID, false).Return([]*model.Board{}, nil)
		th.Store.EXPECT().AddUpdateCategoryBoard("f1tydgc697fcbp8ampr6881jea", utils.Anything, utils.Anything).Return(nil)
		th.Store.EXPECT().GetBoard(board.ID).AnyTimes().Return(board, nil)
		th.Store.EXPECT().GetMemberForBoard(board.ID, "f1tydgc697fcbp8ampr6881jea").AnyTimes().Return(bm1, nil)
		th.Store.EXPECT().GetMemberForBoard(board.ID, "hxxzooc3ff8cubsgtcmpn8733e").AnyTimes().Return(bm2, nil)
		th.Store.EXPECT().GetMemberForBoard(board.ID, "nto73edn5ir6ifimo5a53y1dwa").AnyTimes().Return(bm3, nil)
		th.Store.EXPECT().GetUserByID("f1tydgc697fcbp8ampr6881jea").AnyTimes().Return(user1, nil)
		th.Store.EXPECT().GetUserByID("hxxzooc3ff8cubsgtcmpn8733e").AnyTimes().Return(user2, nil)
		th.Store.EXPECT().GetUserByID("nto73edn5ir6ifimo5a53y1dwa").AnyTimes().Return(user3, nil)

		newBoard, err := th.App.ImportBoardJSONL(r, opts)
		require.NoError(t, err, "import archive should not fail")
		require.Equal(t, board.ID, newBoard.ID, "Board ID should be same")
	})

	t.Run("archive boardMember SchemeAdmin is stripped", func(t *testing.T) {
		const importerID = "f1tydgc697fcbp8ampr6881jea"
		const attackerTargetID = "nto73edn5ir6ifimo5a53y1dwa"

		r := bytes.NewReader([]byte(boardArchive))
		opts := model.ImportArchiveOptions{
			TeamID:     importTestTeamID,
			ModifiedBy: importerID,
		}

		th.expectBoardImportPermissions(importerID, opts.TeamID, model.BoardTypePrivate)

		th.Store.EXPECT().CreateBoardsAndBlocks(gomock.AssignableToTypeOf(&model.BoardsAndBlocks{}), importerID).Return(babs, nil)
		th.Store.EXPECT().GetMembersForBoard(board.ID).AnyTimes().Return([]*model.BoardMember{}, nil)
		th.Store.EXPECT().GetUserCategoryBoards(importerID, importTestTeamID).AnyTimes().Return([]model.CategoryBoards{
			{
				Category: model.Category{
					ID:   "boards_category_id",
					Name: "Boards",
					Type: model.CategoryTypeSystem,
				},
			},
		}, nil)
		th.Store.EXPECT().GetMembersForUser(importerID).AnyTimes().Return([]*model.BoardMember{}, nil)
		th.Store.EXPECT().GetBoardsForUserAndTeam(importerID, importTestTeamID, false).AnyTimes().Return([]*model.Board{}, nil)
		th.Store.EXPECT().AddUpdateCategoryBoard(importerID, utils.Anything, utils.Anything).AnyTimes().Return(nil)
		th.Store.EXPECT().GetBoard(board.ID).AnyTimes().Return(board, nil)
		th.Store.EXPECT().GetMemberForBoard(board.ID, gomock.Any()).AnyTimes().Return(nil, nil)
		th.Store.EXPECT().GetUserByID(gomock.Any()).AnyTimes().DoAndReturn(func(id string) (*model.User, error) {
			return &model.User{ID: id, IsGuest: false}, nil
		})

		th.Store.EXPECT().SaveMember(gomock.Any()).AnyTimes().DoAndReturn(func(i interface{}) (*model.BoardMember, error) {
			m := i.(*model.BoardMember)
			require.False(t, m.UserID == attackerTargetID && m.SchemeAdmin)
			return m, nil
		})

		newBoard, err := th.App.ImportBoardJSONL(r, opts)
		require.NoError(t, err)
		require.Equal(t, board.ID, newBoard.ID)
	})

	t.Run("board validator aborts import before any board is created", func(t *testing.T) {
		r := bytes.NewReader([]byte(asana))

		validatorErr := model.NewErrPermission("access denied to create private boards")
		var validated []*model.Board
		opts := model.ImportArchiveOptions{
			TeamID:     "y5tuzz9yb3y99gmobyc4hg5wnr",
			ModifiedBy: "user",
			BoardValidator: func(board *model.Board) error {
				validated = append(validated, board)
				return validatorErr
			},
		}

		// Inline import validation runs during the pre-pass parse; allow it so
		// the BoardValidator is the check under test.
		th.expectBoardImportPermissions("user", opts.TeamID, model.BoardTypePrivate)

		// No store mutations should be expected: the validator runs during the
		// dedicated pre-pass in ImportArchive and must fail the import before
		// CreateBoardsAndBlocks is ever reached.
		err := th.App.ImportArchive(r, opts)
		require.ErrorIs(t, err, validatorErr)
		require.Len(t, validated, 1)
		require.Equal(t, model.BoardTypePrivate, validated[0].Type)
	})

	t.Run("board validator with non-seekable reader fails before import", func(t *testing.T) {
		// The validator passes, but the reader cannot be rewound for the real
		// import pass, so the import must abort with errArchiveNotSeekable and
		// never persist anything (no CreateBoardsAndBlocks on the mock store).
		var validated []*model.Board
		opts := model.ImportArchiveOptions{
			TeamID:     "y5tuzz9yb3y99gmobyc4hg5wnr",
			ModifiedBy: "user",
			BoardValidator: func(board *model.Board) error {
				validated = append(validated, board)
				return nil
			},
		}

		th.expectBoardImportPermissions("user", opts.TeamID, model.BoardTypePrivate)

		// struct{ io.Reader } hides bytes.Reader's Seek method.
		r := struct{ io.Reader }{bytes.NewReader([]byte(asana))}

		err := th.App.ImportArchive(r, opts)
		require.ErrorIs(t, err, errArchiveNotSeekable)
		require.Len(t, validated, 1)
	})

	t.Run("multi-board archive is not partially imported when a later board is denied", func(t *testing.T) {
		// The archive contains an allowed public board followed by a denied
		// private board. Validation happens up front for the whole archive, so
		// neither board must be persisted (no CreateBoardsAndBlocks is expected
		// on the mock store).
		archive := buildBoardArchive(t,
			&model.Board{ID: "board-open", Title: "Open", Type: model.BoardTypeOpen},
			&model.Board{ID: "board-private", Title: "Private", Type: model.BoardTypePrivate},
		)

		validatorErr := model.NewErrPermission("access denied to create private boards")
		var validated []model.BoardType
		opts := model.ImportArchiveOptions{
			TeamID:     importTestTeamID,
			ModifiedBy: "user",
			BoardValidator: func(board *model.Board) error {
				validated = append(validated, board.Type)
				if board.Type != model.BoardTypeOpen {
					return validatorErr
				}
				return nil
			},
		}

		// Inline import validation runs during the pre-pass parse for each board;
		// allow it so the BoardValidator is the check under test.
		th.expectBoardImportPermissions("user", opts.TeamID, model.BoardTypeOpen)
		th.expectBoardImportPermissions("user", opts.TeamID, model.BoardTypePrivate)

		err := th.App.ImportArchive(bytes.NewReader(archive), opts)
		require.ErrorIs(t, err, validatorErr)
		require.Equal(t, []model.BoardType{model.BoardTypeOpen, model.BoardTypePrivate}, validated)
	})

	t.Run("fix image and attachment", func(t *testing.T) {
		boardMap := map[string]*model.Board{
			"test": board,
		}

		oldFileID1 := "7xhwgf5r15fr3dryfozf1dmy41r.jpg"
		newFileID1 := "7xhwgf5r15fr3dryfozf1dmy42r.jpg"
		oldFileID2 := "7xhwgf5r15fr3dryfozf1dmy43r.jpg"
		newFileID2 := "7xhwgf5r15fr3dryfozf1dmy44r.jpg"

		fileMap := map[string]string{
			oldFileID1: newFileID1,
			oldFileID2: newFileID2,
		}

		imageBlock := &model.Block{
			ID:         "blockID-1",
			ParentID:   "c3zqnh6fsu3f4mr6hzq9hizwske",
			CreatedBy:  "6k6ynxdp47dujjhhojw9nqhmyh",
			ModifiedBy: "6k6ynxdp47dujjhhojw9nqhmyh",
			Schema:     1,
			Type:       "image",
			Title:      "",
			Fields:     map[string]interface{}{"fileId": oldFileID1},
			CreateAt:   1680725585250,
			UpdateAt:   1680725585250,
			DeleteAt:   0,
			BoardID:    board.ID, // Use the same board ID as the board in boardMap
		}

		attachmentBlock := &model.Block{
			ID:         "blockID-2",
			ParentID:   "c3zqnh6fsu3f4mr6hzq9hizwske",
			CreatedBy:  "6k6ynxdp47dujjhhojw9nqhmyh",
			ModifiedBy: "6k6ynxdp47dujjhhojw9nqhmyh",
			Schema:     1,
			Type:       "attachment",
			Title:      "",
			Fields:     map[string]interface{}{"fileId": oldFileID2},
			CreateAt:   1680725585250,
			UpdateAt:   1680725585250,
			DeleteAt:   0,
			BoardID:    board.ID, // Use the same board ID as the board in boardMap
		}

		blockIDs := []string{"blockID-1", "blockID-2"}

		opts := model.QueryBlocksOptions{
			BoardID: board.ID,
		}
		th.Store.EXPECT().GetBlocks(opts).Return([]*model.Block{imageBlock, attachmentBlock}, nil)
		th.Store.EXPECT().GetBlocksByIDs(blockIDs).Return([]*model.Block{imageBlock, attachmentBlock}, nil)
		th.Store.EXPECT().GetBlock(blockIDs[0]).Return(imageBlock, nil).AnyTimes()
		th.Store.EXPECT().GetBlock(blockIDs[1]).Return(attachmentBlock, nil).AnyTimes()
		th.Store.EXPECT().GetMembersForBoard(board.ID).AnyTimes().Return([]*model.BoardMember{}, nil)
		th.Store.EXPECT().GetFileInfo("xhwgf5r15fr3dryfozf1dmy42r").Return(nil, model.NewErrNotFound("file"))
		th.Store.EXPECT().GetFileInfo("xhwgf5r15fr3dryfozf1dmy44r").Return(nil, model.NewErrNotFound("file"))

		th.Store.EXPECT().PatchBlocks(gomock.Any(), "my-userid").Return(nil)
		th.App.fixImagesAttachments(boardMap, fileMap, "test-team", "my-userid")
	})

	t.Run("import private board archive requires create private channel permission", func(t *testing.T) {
		const importerID = "f1tydgc697fcbp8ampr6881jea"

		r := bytes.NewReader([]byte(boardArchive))
		opts := model.ImportArchiveOptions{
			TeamID:     importTestTeamID,
			ModifiedBy: importerID,
		}

		th.API.EXPECT().HasPermissionToTeam(importerID, opts.TeamID, model.PermissionCreatePrivateChannel).Return(false)

		_, err := th.App.ImportBoardJSONL(r, opts)
		require.Error(t, err)
		var permErr *model.ErrPermission
		require.ErrorAs(t, err, &permErr)
	})

	t.Run("import open board archive requires create public channel permission", func(t *testing.T) {
		const importerID = "f1tydgc697fcbp8ampr6881jea"

		r := bytes.NewReader([]byte(openBoardArchive))
		opts := model.ImportArchiveOptions{
			TeamID:     importTestTeamID,
			ModifiedBy: importerID,
		}

		th.API.EXPECT().HasPermissionToTeam(importerID, opts.TeamID, model.PermissionCreatePublicChannel).Return(false)

		_, err := th.App.ImportBoardJSONL(r, opts)
		require.Error(t, err)
		var permErr *model.ErrPermission
		require.ErrorAs(t, err, &permErr)
	})

	t.Run("import open board archive succeeds with create public channel permission", func(t *testing.T) {
		const importerID = "f1tydgc697fcbp8ampr6881jea"

		r := bytes.NewReader([]byte(openBoardArchive))
		opts := model.ImportArchiveOptions{
			TeamID:     importTestTeamID,
			ModifiedBy: importerID,
		}

		th.expectBoardImportPermissions(importerID, opts.TeamID, model.BoardTypeOpen)
		th.Store.EXPECT().CreateBoardsAndBlocks(gomock.AssignableToTypeOf(&model.BoardsAndBlocks{}), importerID).Return(babs, nil)
		th.Store.EXPECT().GetMembersForBoard(board.ID).AnyTimes().Return([]*model.BoardMember{}, nil)
		th.Store.EXPECT().GetUserCategoryBoards(importerID, importTestTeamID).AnyTimes().Return([]model.CategoryBoards{
			{
				Category: model.Category{
					ID:   "boards_category_id",
					Name: "Boards",
					Type: model.CategoryTypeSystem,
				},
			},
		}, nil)
		th.Store.EXPECT().GetMembersForUser(importerID).AnyTimes().Return([]*model.BoardMember{}, nil)
		th.Store.EXPECT().GetBoardsForUserAndTeam(importerID, importTestTeamID, false).AnyTimes().Return([]*model.Board{}, nil)
		th.Store.EXPECT().AddUpdateCategoryBoard(importerID, utils.Anything, utils.Anything).AnyTimes().Return(nil)
		th.Store.EXPECT().GetBoard(board.ID).AnyTimes().Return(board, nil)
		th.Store.EXPECT().GetMemberForBoard(board.ID, gomock.Any()).AnyTimes().Return(nil, nil)
		th.Store.EXPECT().GetUserByID(gomock.Any()).AnyTimes().DoAndReturn(func(id string) (*model.User, error) {
			return &model.User{ID: id, IsGuest: false}, nil
		})

		newBoard, err := th.App.ImportBoardJSONL(r, opts)
		require.NoError(t, err)
		require.Equal(t, board.ID, newBoard.ID)
	})
}

// buildBoardArchive builds an in-memory .boardarchive zip containing a
// version.json and one board.jsonl entry per board, in order.
func buildBoardArchive(t *testing.T, boards ...*model.Board) []byte {
	t.Helper()

	buf := &bytes.Buffer{}
	zw := zip.NewWriter(buf)

	header, err := json.Marshal(model.ArchiveHeader{Version: archiveVersion, Date: utils.GetMillis()})
	require.NoError(t, err)
	versionWriter, err := zw.Create("version.json")
	require.NoError(t, err)
	_, err = versionWriter.Write(header)
	require.NoError(t, err)

	for i, board := range boards {
		line, err := json.Marshal(model.ArchiveLine{Type: "board", Data: mustMarshal(t, board)})
		require.NoError(t, err)

		boardWriter, err := zw.Create(fmt.Sprintf("board-%d/board.jsonl", i))
		require.NoError(t, err)
		_, err = boardWriter.Write(append(line, '\n'))
		require.NoError(t, err)
	}

	require.NoError(t, zw.Close())
	return buf.Bytes()
}

func mustMarshal(t *testing.T, v interface{}) json.RawMessage {
	t.Helper()
	data, err := json.Marshal(v)
	require.NoError(t, err)
	return data
}

func TestEffectiveArchiveEntryMaxSize(t *testing.T) {
	th, tearDown := SetupTestHelper(t)
	defer tearDown()

	t.Run("returns importMaxFileSize when config is unset or larger", func(t *testing.T) {
		th.App.config.MaxFileSize = 0
		require.Equal(t, int64(importMaxFileSize), th.App.effectiveArchiveEntryMaxSize())

		th.App.config.MaxFileSize = int64(importMaxFileSize) * 2
		require.Equal(t, int64(importMaxFileSize), th.App.effectiveArchiveEntryMaxSize())
	})

	t.Run("honors configured MaxFileSize when stricter", func(t *testing.T) {
		th.App.config.MaxFileSize = 1024
		require.Equal(t, int64(1024), th.App.effectiveArchiveEntryMaxSize())
	})
}

func TestParseVersionFile(t *testing.T) {
	t.Run("valid version", func(t *testing.T) {
		ver, err := parseVersionFile(strings.NewReader(`{"version":2}`), importMaxFileSize)
		require.NoError(t, err)
		require.Equal(t, 2, ver)
	})

	t.Run("size limit exceeded", func(t *testing.T) {
		payload := []byte(`{"version":2,"padding":"` + strings.Repeat("x", int(importMaxFileSize)) + `"}`)
		_, err := parseVersionFile(bytes.NewReader(payload), importMaxFileSize)
		require.Error(t, err)
		require.ErrorIs(t, err, errSizeLimitExceeded)
	})
}

func TestImportArchiveVersionFileSizeLimit(t *testing.T) {
	t.Run("valid archive with version.json only", func(t *testing.T) {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		w, err := zw.Create("version.json")
		require.NoError(t, err)
		_, err = w.Write([]byte(`{"version":2}`))
		require.NoError(t, err)
		require.NoError(t, zw.Close())

		th, tearDown := SetupTestHelper(t)
		defer tearDown()

		err = th.App.ImportArchive(bytes.NewReader(buf.Bytes()), model.ImportArchiveOptions{
			TeamID:     "test-team",
			ModifiedBy: "user",
		})
		require.NoError(t, err)
	})

	t.Run("rejects oversized version.json", func(t *testing.T) {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		w, err := zw.Create("version.json")
		require.NoError(t, err)
		payload := []byte(`{"version":2,"padding":"` + strings.Repeat("x", int(importMaxFileSize)) + `"}`)
		_, err = w.Write(payload)
		require.NoError(t, err)
		require.NoError(t, zw.Close())

		th, tearDown := SetupTestHelper(t)
		defer tearDown()

		err = th.App.ImportArchive(bytes.NewReader(buf.Bytes()), model.ImportArchiveOptions{
			TeamID:     "test-team",
			ModifiedBy: "user",
		})
		require.Error(t, err)
		require.ErrorIs(t, err, errSizeLimitExceeded)
	})
}

func TestImportArchiveImageFileSizeLimit(t *testing.T) {
	const (
		boardDir = "testboard"
		teamID   = "abcdefghijklmnopqrstuvwxyz"
	)
	minimalBoardJSONL := `{"type":"board","data":{"id":"bfoi6yy6pa3yzika53spj7pq9ee","teamId":"` + teamID + `","createdBy":"user","modifiedBy":"user","type":"P","title":"Test","createAt":1,"updateAt":1}}
{"type":"block","data":{"id":"ckpc3b1dp3pbw7bqntfryy9jbzo","parentId":"bfoi6yy6pa3yzika53spj7pq9ee","createdBy":"user","modifiedBy":"user","schema":1,"type":"card","title":"Test","fields":{},"createAt":1,"updateAt":1,"boardId":"bfoi6yy6pa3yzika53spj7pq9ee"}}
`

	t.Run("rejects oversized image file and removes partial save", func(t *testing.T) {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		writeZipEntry(t, zw, "version.json", []byte(`{"version":2}`))
		writeZipEntry(t, zw, boardDir+"/board.jsonl", []byte(minimalBoardJSONL))
		writeZipEntry(t, zw, boardDir+"/image.jpg", bytes.Repeat([]byte("x"), int(importMaxFileSize)+1))
		require.NoError(t, zw.Close())

		th, tearDown := SetupTestHelper(t)
		defer tearDown()

		board := &model.Board{
			ID:     "bfoi6yy6pa3yzika53spj7pq9ee",
			TeamID: teamID,
			Title:  "Test",
		}
		block := &model.Block{
			ID:       "ckpc3b1dp3pbw7bqntfryy9jbzo",
			ParentID: board.ID,
			Type:     model.TypeCard,
			BoardID:  board.ID,
		}
		babs := &model.BoardsAndBlocks{
			Boards: []*model.Board{board},
			Blocks: []*model.Block{block},
		}

		th.API.EXPECT().HasPermissionToTeam("user", teamID, model.PermissionCreatePrivateChannel).Return(true).AnyTimes()
		th.API.EXPECT().HasPermissionToTeam("user", teamID, model.PermissionCreatePublicChannel).Return(true).AnyTimes()

		th.Store.EXPECT().CreateBoardsAndBlocks(gomock.AssignableToTypeOf(&model.BoardsAndBlocks{}), "user").Return(babs, nil)
		th.Store.EXPECT().GetBlock(gomock.Any()).Return(nil, model.NewErrNotFound("block")).AnyTimes()
		th.Store.EXPECT().GetBlockHistory(gomock.Any(), gomock.Any()).Return([]*model.Block{}, nil).AnyTimes()
		th.Store.EXPECT().GetMembersForBoard(board.ID).AnyTimes().Return([]*model.BoardMember{}, nil)
		th.Store.EXPECT().GetBoard(board.ID).AnyTimes().Return(board, nil)
		th.Store.EXPECT().GetMemberForBoard(board.ID, "user").AnyTimes().Return(&model.BoardMember{
			BoardID: board.ID,
			UserID:  "user",
		}, nil)
		th.Store.EXPECT().GetUserCategoryBoards("user", teamID).Return([]model.CategoryBoards{
			{
				Category: model.Category{
					Type: "default",
					Name: "Boards",
					ID:   "boards_category_id",
				},
			},
		}, nil)
		th.Store.EXPECT().GetUserCategoryBoards("user", teamID)
		th.Store.EXPECT().CreateCategory(utils.Anything).Return(nil)
		th.Store.EXPECT().GetCategory(utils.Anything).Return(&model.Category{
			ID:   "boards_category_id",
			Name: "Boards",
		}, nil)
		th.Store.EXPECT().GetBoardsForUserAndTeam("user", teamID, false).Return([]*model.Board{}, nil)
		th.Store.EXPECT().GetMembersForUser("user").Return([]*model.BoardMember{}, nil)
		th.Store.EXPECT().AddUpdateCategoryBoard("user", utils.Anything, utils.Anything).Return(nil)
		th.Store.EXPECT().SaveFileInfo(gomock.Any()).Return(nil)

		mockedFileBackend := &mocks.FileBackend{}
		th.App.filesBackend = mockedFileBackend
		writeFileFunc := func(reader io.Reader, path string) int64 {
			n, _ := io.Copy(io.Discard, reader)
			return n
		}
		writeFileErrorFunc := func(reader io.Reader, filePath string) error { return nil }
		mockedFileBackend.On("WriteFile", mock.Anything, mock.Anything).Return(writeFileFunc, writeFileErrorFunc)
		mockedFileBackend.On("RemoveFile", mock.Anything).Return(nil)

		err := th.App.ImportArchive(bytes.NewReader(buf.Bytes()), model.ImportArchiveOptions{
			TeamID:     teamID,
			ModifiedBy: "user",
		})
		require.Error(t, err)
		require.ErrorIs(t, err, errSizeLimitExceeded)
		mockedFileBackend.AssertCalled(t, "RemoveFile", mock.Anything)
	})
}

func TestImportArchiveSkipsEmptyFiles(t *testing.T) {
	const (
		boardDir = "testboard"
		teamID   = "abcdefghijklmnopqrstuvwxyz"
	)
	minimalBoardJSONL := `{"type":"board","data":{"id":"bfoi6yy6pa3yzika53spj7pq9ee","teamId":"` + teamID + `","createdBy":"user","modifiedBy":"user","type":"P","title":"Test","createAt":1,"updateAt":1}}
{"type":"block","data":{"id":"ckpc3b1dp3pbw7bqntfryy9jbzo","parentId":"bfoi6yy6pa3yzika53spj7pq9ee","createdBy":"user","modifiedBy":"user","schema":1,"type":"card","title":"Test","fields":{},"createAt":1,"updateAt":1,"boardId":"bfoi6yy6pa3yzika53spj7pq9ee"}}
`

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	writeZipEntry(t, zw, "version.json", []byte(`{"version":2}`))
	writeZipEntry(t, zw, boardDir+"/board.jsonl", []byte(minimalBoardJSONL))
	writeZipEntry(t, zw, boardDir+"/empty.png", []byte{})
	writeZipEntry(t, zw, boardDir+"/image.jpg", []byte("not empty"))
	require.NoError(t, zw.Close())

	th, tearDown := SetupTestHelper(t)
	defer tearDown()

	board := &model.Board{
		ID:     "bfoi6yy6pa3yzika53spj7pq9ee",
		TeamID: teamID,
		Title:  "Test",
	}
	block := &model.Block{
		ID:       "ckpc3b1dp3pbw7bqntfryy9jbzo",
		ParentID: board.ID,
		Type:     model.TypeCard,
		BoardID:  board.ID,
	}
	babs := &model.BoardsAndBlocks{
		Boards: []*model.Board{board},
		Blocks: []*model.Block{block},
	}

	th.API.EXPECT().HasPermissionToTeam("user", teamID, model.PermissionCreatePrivateChannel).Return(true).AnyTimes()
	th.API.EXPECT().HasPermissionToTeam("user", teamID, model.PermissionCreatePublicChannel).Return(true).AnyTimes()

	th.Store.EXPECT().CreateBoardsAndBlocks(gomock.AssignableToTypeOf(&model.BoardsAndBlocks{}), "user").Return(babs, nil)
	th.Store.EXPECT().GetBlock(gomock.Any()).Return(nil, model.NewErrNotFound("block")).AnyTimes()
	th.Store.EXPECT().GetBlockHistory(gomock.Any(), gomock.Any()).Return([]*model.Block{}, nil).AnyTimes()
	th.Store.EXPECT().GetMembersForBoard(board.ID).AnyTimes().Return([]*model.BoardMember{}, nil)
	th.Store.EXPECT().GetBoard(board.ID).AnyTimes().Return(board, nil)
	th.Store.EXPECT().GetMemberForBoard(board.ID, "user").AnyTimes().Return(&model.BoardMember{
		BoardID: board.ID,
		UserID:  "user",
	}, nil)
	th.Store.EXPECT().GetUserCategoryBoards("user", teamID).Return([]model.CategoryBoards{
		{
			Category: model.Category{
				Type: "default",
				Name: "Boards",
				ID:   "boards_category_id",
			},
		},
	}, nil)
	th.Store.EXPECT().GetUserCategoryBoards("user", teamID)
	th.Store.EXPECT().CreateCategory(utils.Anything).Return(nil)
	th.Store.EXPECT().GetCategory(utils.Anything).Return(&model.Category{
		ID:   "boards_category_id",
		Name: "Boards",
	}, nil)
	th.Store.EXPECT().GetBoardsForUserAndTeam("user", teamID, false).Return([]*model.Board{}, nil)
	th.Store.EXPECT().GetMembersForUser("user").Return([]*model.BoardMember{}, nil)
	th.Store.EXPECT().AddUpdateCategoryBoard("user", utils.Anything, utils.Anything).Return(nil)
	th.Store.EXPECT().GetBlocks(gomock.Any()).Return([]*model.Block{block}, nil)
	// Only the non-empty file is saved.
	th.Store.EXPECT().SaveFileInfo(gomock.Any()).Return(nil).Times(1)

	mockedFileBackend := &mocks.FileBackend{}
	th.App.filesBackend = mockedFileBackend
	writeFileFunc := func(reader io.Reader, path string) int64 {
		n, _ := io.Copy(io.Discard, reader)
		return n
	}
	writeFileErrorFunc := func(reader io.Reader, filePath string) error { return nil }
	mockedFileBackend.On("WriteFile", mock.Anything, mock.MatchedBy(func(p string) bool {
		return strings.HasSuffix(p, ".jpg")
	})).Return(writeFileFunc, writeFileErrorFunc).Once()

	err := th.App.ImportArchive(bytes.NewReader(buf.Bytes()), model.ImportArchiveOptions{
		TeamID:     teamID,
		ModifiedBy: "user",
	})
	require.NoError(t, err)
	mockedFileBackend.AssertNumberOfCalls(t, "WriteFile", 1)
}

func TestImportArchiveSkipsBlocksWithInvalidParent(t *testing.T) {
	const (
		teamID          = "abcdefghijklmnopqrstuvwxyz"
		boardID         = "bfoi6yy6pa3yzika53spj7pq9ee"
		cardID          = "ckpc3b1dp3pbw7bqntfryy9jbzo"
		invalidParentID = "c7w3zfkd3q7gbdgcqmrz4a1ekhy"
		skippedBlockID  = "a3ycb6kq9ogfj8bt7ctmkjqxzcr"
	)
	blockLine := func(id, parentID, blockType, title string) string {
		return `{"type":"block","data":{"id":"` + id + `","parentId":"` + parentID + `","boardId":"` + boardID +
			`","createdBy":"user","modifiedBy":"user","schema":1,"type":"` + blockType + `","title":"` + title +
			`","fields":{},"createAt":1,"updateAt":1}}` + "\n"
	}
	boardJSONL := `{"type":"board","data":{"id":"` + boardID + `","teamId":"` + teamID + `","createdBy":"user","modifiedBy":"user","type":"P","title":"Test","createAt":1,"updateAt":1}}` + "\n" +
		blockLine(cardID, boardID, "card", "card") +
		blockLine("thyoyysp1cpg3xdd7z9bb6wywwr", cardID, "text", "text") +
		blockLine(skippedBlockID, invalidParentID, "comment", "skipped") +
		blockLine("t9r1ej3ndwfrgxx5i3pcnbnzbga", skippedBlockID, "text", "skipped child")

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	writeZipEntry(t, zw, "version.json", []byte(`{"version":2}`))
	writeZipEntry(t, zw, "testboard/board.jsonl", []byte(boardJSONL))
	require.NoError(t, zw.Close())

	th, tearDown := SetupTestHelper(t)
	defer tearDown()

	board := &model.Board{ID: boardID, TeamID: teamID, Title: "Test"}
	babs := &model.BoardsAndBlocks{
		Boards: []*model.Board{board},
		Blocks: []*model.Block{{ID: cardID, ParentID: boardID, Type: model.TypeCard, BoardID: boardID}},
	}

	th.API.EXPECT().HasPermissionToTeam("user", teamID, model.PermissionCreatePrivateChannel).Return(true).AnyTimes()
	th.API.EXPECT().HasPermissionToTeam("user", teamID, model.PermissionCreatePublicChannel).Return(true).AnyTimes()

	th.Store.EXPECT().GetBlock(gomock.Any()).DoAndReturn(func(id string) (*model.Block, error) {
		if id == invalidParentID {
			return &model.Block{ID: id, BoardID: "bkzrtdcbx8jgd3ciyp9ofhuqeqh", Type: model.TypeCard}, nil
		}
		return nil, model.NewErrNotFound("block ID=" + id)
	}).AnyTimes()
	th.Store.EXPECT().GetBlockHistory(gomock.Any(), gomock.Any()).Return([]*model.Block{}, nil).AnyTimes()

	var created *model.BoardsAndBlocks
	th.Store.EXPECT().CreateBoardsAndBlocks(gomock.AssignableToTypeOf(&model.BoardsAndBlocks{}), "user").
		DoAndReturn(func(bab *model.BoardsAndBlocks, _ string) (*model.BoardsAndBlocks, error) {
			created = bab
			return babs, nil
		})
	th.Store.EXPECT().GetMembersForBoard(board.ID).AnyTimes().Return([]*model.BoardMember{}, nil)
	th.Store.EXPECT().GetBoard(board.ID).AnyTimes().Return(board, nil)
	th.Store.EXPECT().GetMemberForBoard(board.ID, "user").AnyTimes().Return(&model.BoardMember{
		BoardID: board.ID,
		UserID:  "user",
	}, nil)
	th.Store.EXPECT().GetUserCategoryBoards("user", teamID).Return([]model.CategoryBoards{
		{
			Category: model.Category{
				Type: "default",
				Name: "Boards",
				ID:   "boards_category_id",
			},
		},
	}, nil)
	th.Store.EXPECT().GetUserCategoryBoards("user", teamID)
	th.Store.EXPECT().CreateCategory(utils.Anything).Return(nil)
	th.Store.EXPECT().GetCategory(utils.Anything).Return(&model.Category{
		ID:   "boards_category_id",
		Name: "Boards",
	}, nil)
	th.Store.EXPECT().GetBoardsForUserAndTeam("user", teamID, false).Return([]*model.Board{}, nil)
	th.Store.EXPECT().GetMembersForUser("user").Return([]*model.BoardMember{}, nil)
	th.Store.EXPECT().AddUpdateCategoryBoard("user", utils.Anything, utils.Anything).Return(nil)
	th.Store.EXPECT().GetBlocks(gomock.Any()).Return([]*model.Block{}, nil)

	err := th.App.ImportArchive(bytes.NewReader(buf.Bytes()), model.ImportArchiveOptions{
		TeamID:     teamID,
		ModifiedBy: "user",
	})
	require.NoError(t, err)
	require.NotNil(t, created)

	titles := make([]string, 0, len(created.Blocks))
	for _, block := range created.Blocks {
		titles = append(titles, block.Title)
	}
	require.ElementsMatch(t, []string{"card", "text"}, titles)
}

func TestImportArchiveOrphanFileSizeLimit(t *testing.T) {
	t.Run("rejects oversized orphan file", func(t *testing.T) {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		writeZipEntry(t, zw, "version.json", []byte(`{"version":2}`))
		writeZipEntry(t, zw, "orphan/image.jpg", bytes.Repeat([]byte("x"), int(importMaxFileSize)+1))
		require.NoError(t, zw.Close())

		th, tearDown := SetupTestHelper(t)
		defer tearDown()

		err := th.App.ImportArchive(bytes.NewReader(buf.Bytes()), model.ImportArchiveOptions{
			TeamID:     "test-team",
			ModifiedBy: "user",
		})
		require.Error(t, err)
		require.ErrorIs(t, err, errSizeLimitExceeded)
	})
}

func writeZipEntry(t *testing.T, zw *zip.Writer, name string, content []byte) {
	t.Helper()
	w, err := zw.Create(name)
	require.NoError(t, err)
	_, err = w.Write(content)
	require.NoError(t, err)
}

func TestParseBoardsAndBlocksNormalizesLegacyFileFields(t *testing.T) {
	const (
		teamID  = "abcdefghijklmnopqrstuvwxyz"
		boardID = "bfoi6yy6pa3yzika53spj7pq9ee"
	)
	//nolint:lll
	boardLine := `{"type":"board","data":{"id":"` + boardID + `","teamId":"` + teamID + `","createdBy":"user","modifiedBy":"user","type":"P","title":"Test","createAt":1,"updateAt":1}}`

	t.Run("moves a legacy attachmentId to fileId", func(t *testing.T) {
		th, tearDown := SetupTestHelper(t)
		defer tearDown()
		th.expectBoardImportPermissions("user", teamID, model.BoardTypePrivate)

		//nolint:lll
		jsonl := boardLine + "\n" +
			`{"type":"block","data":{"id":"ckpc3b1dp3pbw7bqntfryy9jbzo","parentId":"` + boardID + `","createdBy":"user","modifiedBy":"user","schema":1,"type":"attachment","title":"A","fields":{"attachmentId":"7abcdefghijklmnopqrstuvwxyz.txt"},"createAt":1,"updateAt":1}}` + "\n"

		bab, _, err := th.App.parseBoardsAndBlocks(bytes.NewReader([]byte(jsonl)), model.ImportArchiveOptions{TeamID: teamID, ModifiedBy: "user"})
		require.NoError(t, err)
		require.Len(t, bab.Blocks, 1)

		block := bab.Blocks[0]
		require.Equal(t, "7abcdefghijklmnopqrstuvwxyz.txt", block.Fields["fileId"])
		_, hasAttachment := block.Fields["attachmentId"]
		require.False(t, hasAttachment)
	})

	t.Run("normalizes before validating so a traversal attachmentId is rejected as a file id", func(t *testing.T) {
		th, tearDown := SetupTestHelper(t)
		defer tearDown()
		th.expectBoardImportPermissions("user", teamID, model.BoardTypePrivate)

		//nolint:lll
		jsonl := boardLine + "\n" +
			`{"type":"block","data":{"id":"ckpc3b1dp3pbw7bqntfryy9jbzo","parentId":"` + boardID + `","createdBy":"user","modifiedBy":"user","schema":1,"type":"attachment","title":"A","fields":{"attachmentId":"../../../.../../././././././././filePath"},"createAt":1,"updateAt":1}}` + "\n"

		_, _, err := th.App.parseBoardsAndBlocks(bytes.NewReader([]byte(jsonl)), model.ImportArchiveOptions{TeamID: teamID, ModifiedBy: "user"})
		require.Error(t, err)
		// The error must come from validating the promoted fileId, proving normalize
		// ran before validation rather than the block being rejected for another reason.
		require.ErrorContains(t, err, "Invalid Block ID")
	})
}

//nolint:lll
const openBoardArchive = `{"type":"board","data":{"id":"bfoi6yy6pa3yzika53spj7pq9ee","teamId":"wsmqbtwb5jb35jb3mtp85c8a9h","createdBy":"f1tydgc697fcbp8ampr6881jea","modifiedBy":"f1tydgc697fcbp8ampr6881jea","type":"O","minimumRole":"","title":"Open Import Test","createAt":1672750481591,"updateAt":1672750481591}}
{"type":"block","data":{"id":"ckpc3b1dp3pbw7bqntfryy9jbzo","parentId":"bjaqxtbyqz3bu7pgyddpgpms74a","createdBy":"f1tydgc697fcbp8ampr6881jea","modifiedBy":"f1tydgc697fcbp8ampr6881jea","schema":1,"type":"card","title":"Test","fields":{"contentOrder":[],"icon":"","isTemplate":false,"properties":{}},"createAt":1672750481612,"updateAt":1672845003530,"deleteAt":0,"boardId":"bfoi6yy6pa3yzika53spj7pq9ee"}}
`

//nolint:lll
const asana = `{"version":1,"date":1614714686842}
{"type":"block","data":{"id":"d14b9df9-1f31-4732-8a64-92bc7162cd28","fields":{"icon":"","description":"","cardProperties":[{"id":"3bdcbaeb-bc78-4884-8531-a0323b74676a","name":"Section","type":"select","options":[{"id":"d8d94ef1-5e74-40bb-8be5-fc0eb3f47732","value":"Planning","color":"propColorGray"},{"id":"454559bb-b788-4ff6-873e-04def8491d2c","value":"Milestones","color":"propColorBrown"},{"id":"deaab476-c690-48df-828f-725b064dc476","value":"Next steps","color":"propColorOrange"},{"id":"2138305a-3157-461c-8bbe-f19ebb55846d","value":"Comms Plan","color":"propColorYellow"}]}]},"createAt":1614714686836,"updateAt":1614714686836,"deleteAt":0,"schema":1,"parentId":"","rootId":"d14b9df9-1f31-4732-8a64-92bc7162cd28","modifiedBy":"","type":"board","title":"Cross-Functional Project Plan"}}
{"type":"block","data":{"id":"2c1873e0-1484-407d-8b2c-3c3b5a2a9f9e","fields":{"sortOptions":[],"visiblePropertyIds":[],"visibleOptionIds":[],"hiddenOptionIds":[],"filter":{"operation":"and","filters":[]},"cardOrder":[],"columnWidths":{},"viewType":"board"},"createAt":1614714686840,"updateAt":1614714686840,"deleteAt":0,"schema":1,"parentId":"d14b9df9-1f31-4732-8a64-92bc7162cd28","rootId":"d14b9df9-1f31-4732-8a64-92bc7162cd28","modifiedBy":"","type":"view","title":"Board View"}}
{"type":"block","data":{"id":"520c332b-adf5-4a32-88ab-43655c8b6aa2","fields":{"icon":"","properties":{"3bdcbaeb-bc78-4884-8531-a0323b74676a":"d8d94ef1-5e74-40bb-8be5-fc0eb3f47732"},"contentOrder":["deb3966c-6d56-43b1-8e95-36806877ce81"]},"createAt":1614714686841,"updateAt":1614714686841,"deleteAt":0,"schema":1,"parentId":"d14b9df9-1f31-4732-8a64-92bc7162cd28","rootId":"d14b9df9-1f31-4732-8a64-92bc7162cd28","modifiedBy":"","type":"card","title":"[READ ME] - Instructions for using this template"}}
{"type":"block","data":{"id":"deb3966c-6d56-43b1-8e95-36806877ce81","fields":{},"createAt":1614714686841,"updateAt":1614714686841,"deleteAt":0,"schema":1,"parentId":"520c332b-adf5-4a32-88ab-43655c8b6aa2","rootId":"d14b9df9-1f31-4732-8a64-92bc7162cd28","modifiedBy":"","type":"text","title":"This project template is set up in List View with sections and Asana-created Custom Fields to help you track your team's work. We've provided some example content in this template to get you started, but you should add tasks, change task names, add more Custom Fields, and change any other info to make this project your own.\n\nSend feedback about this template: https://asa.na/templatesfeedback"}}
{"type":"block","data":{"id":"be791f66-a5e5-4408-82f6-cb1280f5bc45","fields":{"icon":"","properties":{"3bdcbaeb-bc78-4884-8531-a0323b74676a":"d8d94ef1-5e74-40bb-8be5-fc0eb3f47732"},"contentOrder":["2688b31f-e7ff-4de1-87ae-d4b5570f8712"]},"createAt":1614714686841,"updateAt":1614714686841,"deleteAt":0,"schema":1,"parentId":"d14b9df9-1f31-4732-8a64-92bc7162cd28","rootId":"d14b9df9-1f31-4732-8a64-92bc7162cd28","modifiedBy":"","type":"card","title":"Redesign the landing page of our website"}}
{"type":"block","data":{"id":"2688b31f-e7ff-4de1-87ae-d4b5570f8712","fields":{},"createAt":1614714686841,"updateAt":1614714686841,"deleteAt":0,"schema":1,"parentId":"be791f66-a5e5-4408-82f6-cb1280f5bc45","rootId":"d14b9df9-1f31-4732-8a64-92bc7162cd28","modifiedBy":"","type":"text","title":"Redesign the landing page to focus on the main persona."}}
{"type":"block","data":{"id":"98f74948-1700-4a3c-8cc2-8bb632499def","fields":{"icon":"","properties":{"3bdcbaeb-bc78-4884-8531-a0323b74676a":"454559bb-b788-4ff6-873e-04def8491d2c"},"contentOrder":[]},"createAt":1614714686841,"updateAt":1614714686841,"deleteAt":0,"schema":1,"parentId":"d14b9df9-1f31-4732-8a64-92bc7162cd28","rootId":"d14b9df9-1f31-4732-8a64-92bc7162cd28","modifiedBy":"","type":"card","title":"[EXAMPLE TASK] Consider trying a new email marketing service"}}
{"type":"block","data":{"id":"142fba5d-05e6-4865-83d9-b3f54d9de96e","fields":{"icon":"","properties":{"3bdcbaeb-bc78-4884-8531-a0323b74676a":"454559bb-b788-4ff6-873e-04def8491d2c"},"contentOrder":[]},"createAt":1614714686841,"updateAt":1614714686841,"deleteAt":0,"schema":1,"parentId":"d14b9df9-1f31-4732-8a64-92bc7162cd28","rootId":"d14b9df9-1f31-4732-8a64-92bc7162cd28","modifiedBy":"","type":"card","title":"[EXAMPLE TASK] Budget finalization"}}
{"type":"block","data":{"id":"ca6670b1-b034-4e42-8971-c659b478b9e0","fields":{"icon":"","properties":{"3bdcbaeb-bc78-4884-8531-a0323b74676a":"deaab476-c690-48df-828f-725b064dc476"},"contentOrder":[]},"createAt":1614714686841,"updateAt":1614714686841,"deleteAt":0,"schema":1,"parentId":"d14b9df9-1f31-4732-8a64-92bc7162cd28","rootId":"d14b9df9-1f31-4732-8a64-92bc7162cd28","modifiedBy":"","type":"card","title":"[EXAMPLE TASK] Find a venue for the holiday party"}}
{"type":"block","data":{"id":"db1dd596-0999-4741-8b05-72ca8e438e31","fields":{"icon":"","properties":{"3bdcbaeb-bc78-4884-8531-a0323b74676a":"deaab476-c690-48df-828f-725b064dc476"},"contentOrder":[]},"createAt":1614714686841,"updateAt":1614714686841,"deleteAt":0,"schema":1,"parentId":"d14b9df9-1f31-4732-8a64-92bc7162cd28","rootId":"d14b9df9-1f31-4732-8a64-92bc7162cd28","modifiedBy":"","type":"card","title":"[EXAMPLE TASK] Approve campaign copy"}}
{"type":"block","data":{"id":"16861c05-f31f-46af-8429-80a87b5aa93a","fields":{"icon":"","properties":{"3bdcbaeb-bc78-4884-8531-a0323b74676a":"2138305a-3157-461c-8bbe-f19ebb55846d"},"contentOrder":[]},"createAt":1614714686841,"updateAt":1614714686841,"deleteAt":0,"schema":1,"parentId":"d14b9df9-1f31-4732-8a64-92bc7162cd28","rootId":"d14b9df9-1f31-4732-8a64-92bc7162cd28","modifiedBy":"","type":"card","title":"[EXAMPLE TASK] Send out updated attendee list"}}
`

//nolint:lll
const boardArchive = `{"type":"board","data":{"id":"bfoi6yy6pa3yzika53spj7pq9ee","teamId":"wsmqbtwb5jb35jb3mtp85c8a9h","channelId":"","createdBy":"nto73edn5ir6ifimo5a53y1dwa","modifiedBy":"nto73edn5ir6ifimo5a53y1dwa","type":"P","minimumRole":"","title":"Custom","description":"","icon":"","showDescription":false,"isTemplate":false,"templateVersion":0,"properties":{},"cardProperties":[{"id":"aonihehbifijmx56aqzu3cc7w1r","name":"Status","options":[],"type":"select"},{"id":"aohjkzt769rxhtcz1o9xcoce5to","name":"Person","options":[],"type":"person"}],"createAt":1672750481591,"updateAt":1672750481591,"deleteAt":0}}
{"type":"block","data":{"id":"ckpc3b1dp3pbw7bqntfryy9jbzo","parentId":"bjaqxtbyqz3bu7pgyddpgpms74a","createdBy":"nto73edn5ir6ifimo5a53y1dwa","modifiedBy":"nto73edn5ir6ifimo5a53y1dwa","schema":1,"type":"card","title":"Test","fields":{"contentOrder":[],"icon":"","isTemplate":false,"properties":{"aohjkzt769rxhtcz1o9xcoce5to":"hxxzooc3ff8cubsgtcmpn8733e"}},"createAt":1672750481612,"updateAt":1672845003530,"deleteAt":0,"boardId":"bfoi6yy6pa3yzika53spj7pq9ee"}}
{"type":"block","data":{"id":"v7tdajwpm47r3u8duedk89bhxar","parentId":"bpypang3a3errqstj1agx9kuqay","createdBy":"nto73edn5ir6ifimo5a53y1dwa","modifiedBy":"nto73edn5ir6ifimo5a53y1dwa","schema":1,"type":"view","title":"Board view","fields":{"cardOrder":["crsyw7tbr3pnjznok6ppngmmyya","c5titiemp4pgaxbs4jksgybbj4y"],"collapsedOptionIds":[],"columnCalculations":{},"columnWidths":{},"defaultTemplateId":"","filter":{"filters":[],"operation":"and"},"hiddenOptionIds":[],"kanbanCalculations":{},"sortOptions":[],"viewType":"board","visibleOptionIds":[],"visiblePropertyIds":["aohjkzt769rxhtcz1o9xcoce5to"]},"createAt":1672750481626,"updateAt":1672750481626,"deleteAt":0,"boardId":"bfoi6yy6pa3yzika53spj7pq9ee"}}
{"type":"boardMember","data":{"boardId":"bfoi6yy6pa3yzika53spj7pq9ee","userId":"f1tydgc697fcbp8ampr6881jea","roles":"","minimumRole":"","schemeAdmin":false,"schemeEditor":false,"schemeCommenter":false,"schemeViewer":true,"synthetic":false}}
{"type":"boardMember","data":{"boardId":"bfoi6yy6pa3yzika53spj7pq9ee","userId":"hxxzooc3ff8cubsgtcmpn8733e","roles":"","minimumRole":"","schemeAdmin":false,"schemeEditor":false,"schemeCommenter":false,"schemeViewer":true,"synthetic":false}}
{"type":"boardMember","data":{"boardId":"bfoi6yy6pa3yzika53spj7pq9ee","userId":"nto73edn5ir6ifimo5a53y1dwa","roles":"","minimumRole":"","schemeAdmin":true,"schemeEditor":false,"schemeCommenter":false,"schemeViewer":false,"synthetic":false}}
`
