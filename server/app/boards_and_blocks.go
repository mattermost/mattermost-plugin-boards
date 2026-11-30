// Copyright (c) 2020-present Mattermost, Inc. All Rights Reserved.
// See LICENSE.txt for license information.

package app

import (
	"github.com/mattermost/mattermost-plugin-boards/server/model"
	"github.com/mattermost/mattermost-plugin-boards/server/services/notify"

	"github.com/mattermost/mattermost/server/public/shared/mlog"
)

func (a *App) CreateBoardsAndBlocks(bab *model.BoardsAndBlocks, userID string, addMember bool) (*model.BoardsAndBlocks, error) {
	// Reject blocks that reference files not belonging to their board.
	boardsByID := make(map[string]*model.Board, len(bab.Boards))
	for _, board := range bab.Boards {
		boardsByID[board.ID] = board
	}
	for _, block := range bab.Blocks {
		block.NormalizeLegacyFileFields()
		board, ok := boardsByID[block.BoardID]
		if !ok {
			continue
		}
		if err := a.validateFileRefsInFields(board.TeamID, block.BoardID, block.ID, block.Fields); err != nil {
			return nil, err
		}
	}

	invalidParentBlocks, parentErr := a.blocksWithInvalidParent(bab)
	if parentErr != nil {
		return nil, parentErr
	}
	if len(invalidParentBlocks) > 0 {
		return nil, newInvalidBlockParentError(invalidParentBlocks[0].ID, invalidParentBlocks[0].ParentID)
	}

	for _, board := range bab.Boards {
		if err := a.validateBoardChannelReadAccess(userID, board.ChannelID); err != nil {
			return nil, err
		}
	}

	var newBab *model.BoardsAndBlocks
	var members []*model.BoardMember
	var err error

	if addMember {
		newBab, members, err = a.store.CreateBoardsAndBlocksWithAdmin(bab, userID)
	} else {
		newBab, err = a.store.CreateBoardsAndBlocks(bab, userID)
	}

	if err != nil {
		return nil, err
	}

	// all new boards should belong to the same team
	teamID := newBab.Boards[0].TeamID

	// This can be synchronous because this action is not common
	for _, board := range newBab.Boards {
		a.wsAdapter.BroadcastBoardChange(teamID, board)
	}

	for _, block := range newBab.Blocks {
		b := block
		a.wsAdapter.BroadcastBlockChange(teamID, b)
		a.metrics.IncrementBlocksInserted(1)
		a.webhook.NotifyUpdate(b)
		a.notifyBlockChanged(notify.Add, b, nil, userID)
	}

	if addMember {
		for _, member := range members {
			a.wsAdapter.BroadcastMemberChange(teamID, member.BoardID, member)
		}
	}

	for _, board := range newBab.Boards {
		if !board.IsTemplate {
			if err := a.addBoardsToDefaultCategory(userID, board.TeamID, []*model.Board{board}); err != nil {
				return nil, err
			}
		}
	}

	return newBab, nil
}

// blocksWithInvalidParent returns the blocks in bab whose parent is another board
// in bab, or a block (live or deleted) on a different board. Imported and template
// blocks keep parent IDs that no longer resolve (e.g. the board ID from before
// GenerateBoardsAndBlocksIDs), so parents that are not found are allowed.
func (a *App) blocksWithInvalidParent(bab *model.BoardsAndBlocks) ([]*model.Block, error) {
	boardIDs := make(map[string]bool, len(bab.Boards))
	for _, board := range bab.Boards {
		boardIDs[board.ID] = true
	}
	blocksByID := make(map[string]*model.Block, len(bab.Blocks))
	for _, block := range bab.Blocks {
		blocksByID[block.ID] = block
	}

	var invalid []*model.Block
	storedParents := make(map[string]*model.Block)
	for _, block := range bab.Blocks {
		parentID := block.ParentID
		if parentID == "" || parentID == block.BoardID {
			continue
		}
		if boardIDs[parentID] {
			invalid = append(invalid, block)
			continue
		}
		parent, ok := blocksByID[parentID]
		if !ok {
			if parent, ok = storedParents[parentID]; !ok {
				var err error
				if parent, err = a.getStoredOrDeletedBlock(parentID); err != nil {
					return nil, err
				}
				storedParents[parentID] = parent
			}
		}
		if parent != nil && parent.BoardID != block.BoardID {
			invalid = append(invalid, block)
		}
	}
	return invalid, nil
}

// getStoredOrDeletedBlock returns the live block with the given ID, or its latest
// history entry if it has been deleted, or nil if it never existed.
func (a *App) getStoredOrDeletedBlock(blockID string) (*model.Block, error) {
	block, err := a.store.GetBlock(blockID)
	if err == nil {
		return block, nil
	}
	if !model.IsErrNotFound(err) {
		return nil, err
	}
	history, err := a.store.GetBlockHistory(blockID, model.QueryBlockHistoryOptions{Limit: 1, Descending: true})
	if err != nil {
		return nil, err
	}
	if len(history) == 0 {
		return nil, nil
	}
	return history[0], nil
}

func (a *App) PatchBoardsAndBlocks(pbab *model.PatchBoardsAndBlocks, userID string) (*model.BoardsAndBlocks, error) {
	for _, patch := range pbab.BlockPatches {
		if patch == nil {
			continue
		}

		if err := model.ValidateBlockPatch(patch); err != nil {
			return nil, err
		}
		patch.RemoveLegacyFileFields()
	}

	oldBlocks, err := a.store.GetBlocksByIDs(pbab.BlockIDs)
	if err != nil {
		return nil, err
	}

	oldBlocksMap := map[string]*model.Block{}
	for _, block := range oldBlocks {
		oldBlocksMap[block.ID] = block
	}

	boardCache := make(map[string]*model.Board)
	for i, patch := range pbab.BlockPatches {
		if patch == nil || patch.UpdatedFields == nil {
			continue
		}
		blockID := pbab.BlockIDs[i]
		block, ok := oldBlocksMap[blockID]
		if !ok {
			continue
		}
		board, ok := boardCache[block.BoardID]
		if !ok {
			board, err = a.store.GetBoard(block.BoardID)
			if err != nil {
				return nil, err
			}
			boardCache[block.BoardID] = board
		}
		if err = a.validateFileRefsInFields(board.TeamID, block.BoardID, blockID, patch.UpdatedFields); err != nil {
			return nil, err
		}
	}

	for i, patch := range pbab.BlockPatches {
		if patch == nil || patch.ParentID == nil {
			continue
		}
		block, ok := oldBlocksMap[pbab.BlockIDs[i]]
		if !ok {
			continue
		}
		if err = a.validateBlockParent(block.BoardID, block.ID, *patch.ParentID, nil); err != nil {
			return nil, err
		}
	}

	for i, boardID := range pbab.BoardIDs {
		patch := pbab.BoardPatches[i]
		if patch == nil {
			continue
		}
		var board *model.Board
		board, err = a.store.GetBoard(boardID)
		if err != nil {
			return nil, err
		}
		if err = a.validateBoardChannelPatchAccess(userID, board, patch); err != nil {
			return nil, err
		}
	}

	bab, err := a.store.PatchBoardsAndBlocks(pbab, userID)
	if err != nil {
		return nil, err
	}

	a.blockChangeNotifier.Enqueue(func() error {
		teamID := bab.Boards[0].TeamID

		for _, block := range bab.Blocks {
			oldBlock, ok := oldBlocksMap[block.ID]
			if !ok {
				a.logger.Error("Error notifying for block change on patch boards and blocks; cannot get old block", mlog.String("blockID", block.ID))
				continue
			}

			b := block
			a.metrics.IncrementBlocksPatched(1)
			a.wsAdapter.BroadcastBlockChange(teamID, b)
			a.webhook.NotifyUpdate(b)
			a.notifyBlockChanged(notify.Update, b, oldBlock, userID)
		}

		for _, board := range bab.Boards {
			a.wsAdapter.BroadcastBoardChange(board.TeamID, board)
		}
		return nil
	})

	return bab, nil
}

func (a *App) DeleteBoardsAndBlocks(dbab *model.DeleteBoardsAndBlocks, userID string) error {
	firstBoard, err := a.store.GetBoard(dbab.Boards[0])
	if err != nil {
		return err
	}

	// we need the block entity to notify of the block changes, so we
	// fetch and store the blocks first
	blocks := []*model.Block{}
	for _, blockID := range dbab.Blocks {
		block, err := a.store.GetBlock(blockID)
		if err != nil {
			return err
		}
		blocks = append(blocks, block)
	}

	if err := a.store.DeleteBoardsAndBlocks(dbab, userID); err != nil {
		return err
	}

	a.blockChangeNotifier.Enqueue(func() error {
		for _, block := range blocks {
			a.wsAdapter.BroadcastBlockDelete(firstBoard.TeamID, block.ID, block.BoardID)
			a.metrics.IncrementBlocksDeleted(1)
			a.notifyBlockChanged(notify.Update, block, block, userID)
		}

		for _, boardID := range dbab.Boards {
			a.wsAdapter.BroadcastBoardDelete(firstBoard.TeamID, boardID)
		}
		return nil
	})

	return nil
}
