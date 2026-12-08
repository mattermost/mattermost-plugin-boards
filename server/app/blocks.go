// Copyright (c) 2020-present Mattermost, Inc. All Rights Reserved.
// See LICENSE.txt for license information.

package app

import (
	"errors"
	"fmt"

	"github.com/mattermost/mattermost-plugin-boards/server/model"
	"github.com/mattermost/mattermost-plugin-boards/server/services/notify"
	"github.com/mattermost/mattermost-plugin-boards/server/utils"

	"github.com/mattermost/mattermost/server/public/shared/mlog"
)

var ErrBlocksFromMultipleBoards = errors.New("the block set contain blocks from multiple boards")

func (a *App) GetBlocks(boardID, parentID string, blockType string) ([]*model.Block, error) {
	if boardID == "" {
		return []*model.Block{}, nil
	}

	if blockType != "" && parentID != "" {
		return a.store.GetBlocksWithParentAndType(boardID, parentID, blockType)
	}

	if blockType != "" {
		return a.store.GetBlocksWithType(boardID, blockType)
	}

	return a.store.GetBlocksWithParent(boardID, parentID)
}

func (a *App) DuplicateBlock(boardID string, blockID string, userID string, asTemplate bool) ([]*model.Block, error) {
	board, err := a.GetBoard(boardID)
	if err != nil {
		return nil, err
	}
	if board == nil {
		return nil, fmt.Errorf("cannot fetch board %s for DuplicateBlock: %w", boardID, err)
	}

	blocks, err := a.store.DuplicateBlock(boardID, blockID, userID, asTemplate)
	if err != nil {
		return nil, err
	}

	err = a.CopyAndUpdateCardFiles(boardID, userID, blocks, asTemplate)
	if err != nil {
		for _, block := range blocks {
			if dErr := a.store.DeleteBlock(block.ID, userID); dErr != nil {
				a.logger.Error("Cannot delete block after duplication error when updating block's file info",
					mlog.String("blockID", block.ID), mlog.Err(dErr))
			}
		}
		return nil, fmt.Errorf("could not patch file IDs while duplicating block %s: %w", blockID, err)
	}

	a.blockChangeNotifier.Enqueue(func() error {
		for _, block := range blocks {
			a.wsAdapter.BroadcastBlockChange(board.TeamID, block)
		}
		return nil
	})

	return blocks, err
}

func (a *App) PatchBlock(blockID string, blockPatch *model.BlockPatch, modifiedByID string) (*model.Block, error) {
	return a.PatchBlockAndNotify(blockID, blockPatch, modifiedByID, false)
}

func (a *App) PatchBlockAndNotify(blockID string, blockPatch *model.BlockPatch, modifiedByID string, disableNotify bool) (*model.Block, error) {
	if err := model.ValidateBlockPatch(blockPatch); err != nil {
		return nil, err
	}

	oldBlock, err := a.store.GetBlock(blockID)
	if err != nil {
		return nil, err
	}

	board, err := a.store.GetBoard(oldBlock.BoardID)
	if err != nil {
		return nil, err
	}

	// Reject patches that reference files not belonging to this board.
	if blockPatch.UpdatedFields != nil {
		err = a.validateFileRefsInFields(board.TeamID, oldBlock.BoardID, blockID, blockPatch.UpdatedFields)
		if err != nil {
			return nil, err
		}
	}

	if blockPatch.ParentID != nil {
		if err = a.validateBlockParent(oldBlock.BoardID, blockID, *blockPatch.ParentID, nil); err != nil {
			return nil, err
		}
	}

	err = a.store.PatchBlock(blockID, blockPatch, modifiedByID)
	if err != nil {
		return nil, err
	}

	a.metrics.IncrementBlocksPatched(1)
	block, err := a.store.GetBlock(blockID)
	if err != nil {
		return nil, err
	}
	a.blockChangeNotifier.Enqueue(func() error {
		// broadcast on websocket
		a.wsAdapter.BroadcastBlockChange(board.TeamID, block)

		// broadcast on webhooks
		a.webhook.NotifyUpdate(block)

		// send notifications
		if !disableNotify {
			a.notifyBlockChanged(notify.Update, block, oldBlock, modifiedByID)
		}
		return nil
	})
	return block, nil
}

func (a *App) PatchBlocks(teamID string, blockPatches *model.BlockPatchBatch, modifiedByID string) error {
	return a.PatchBlocksAndNotify(teamID, blockPatches, modifiedByID, false)
}

func (a *App) PatchBlocksAndNotify(teamID string, blockPatches *model.BlockPatchBatch, modifiedByID string, disableNotify bool) error {
	for i := range blockPatches.BlockPatches {
		if err := model.ValidateBlockPatch(&blockPatches.BlockPatches[i]); err != nil {
			return err
		}
	}

	oldBlocks, err := a.store.GetBlocksByIDs(blockPatches.BlockIDs)
	if err != nil {
		return err
	}

	// Build a lookup so we can pair each patch with its block regardless of DB return order.
	blockByID := make(map[string]*model.Block, len(oldBlocks))
	for _, b := range oldBlocks {
		blockByID[b.ID] = b
	}

	// Reject patches that reference files not belonging to the target board.
	boardCache := make(map[string]*model.Board)
	for i, patch := range blockPatches.BlockPatches {
		if patch.UpdatedFields == nil {
			continue
		}
		block, ok := blockByID[blockPatches.BlockIDs[i]]
		if !ok {
			continue
		}
		board, ok := boardCache[block.BoardID]
		if !ok {
			var bErr error
			board, bErr = a.store.GetBoard(block.BoardID)
			if bErr != nil {
				return bErr
			}
			boardCache[block.BoardID] = board
		}
		if err := a.validateFileRefsInFields(board.TeamID, block.BoardID, block.ID, patch.UpdatedFields); err != nil {
			return err
		}
	}

	for i, patch := range blockPatches.BlockPatches {
		if patch.ParentID == nil {
			continue
		}
		block, ok := blockByID[blockPatches.BlockIDs[i]]
		if !ok {
			continue
		}
		if err := a.validateBlockParent(block.BoardID, block.ID, *patch.ParentID, nil); err != nil {
			return err
		}
	}

	if err := a.store.PatchBlocks(blockPatches, modifiedByID); err != nil {
		return err
	}

	a.blockChangeNotifier.Enqueue(func() error {
		a.metrics.IncrementBlocksPatched(len(oldBlocks))
		for _, blockID := range blockPatches.BlockIDs {
			newBlock, err := a.store.GetBlock(blockID)
			if err != nil {
				return err
			}
			a.wsAdapter.BroadcastBlockChange(teamID, newBlock)
			a.webhook.NotifyUpdate(newBlock)
			if !disableNotify {
				a.notifyBlockChanged(notify.Update, newBlock, blockByID[blockID], modifiedByID)
			}
		}
		return nil
	})
	return nil
}

// validateFileRefsInFields checks that any file referenced in a block's field
// map belongs to the given board. It checks both BlockFieldFileId and
// BlockFieldAttachmentId. blockID is used only for error messages.
func (a *App) validateFileRefsInFields(teamID, boardID, blockID string, fields map[string]interface{}) error {
	if fileID, ok := fields[model.BlockFieldFileId].(string); ok && fileID != "" {
		if err := a.validateFileOwnershipForBlockWrite(teamID, boardID, fileID); err != nil {
			return fmt.Errorf("unauthorized file reference in block %s: %w", blockID, err)
		}
	}
	if attachmentID, ok := fields[model.BlockFieldAttachmentId].(string); ok && attachmentID != "" {
		if err := a.validateFileOwnershipForBlockWrite(teamID, boardID, attachmentID); err != nil {
			return fmt.Errorf("unauthorized file reference in block %s: %w", blockID, err)
		}
	}
	return nil
}

// validateBlockParent checks that parentID is empty, the block's own board, or a
// block on the same board. Blocks in batch are being written together with the
// block and take precedence over stored blocks with the same ID.
func (a *App) validateBlockParent(boardID, blockID, parentID string, batch map[string]*model.Block) error {
	if parentID == "" || parentID == boardID {
		return nil
	}

	parent, ok := batch[parentID]
	if !ok {
		var err error
		parent, err = a.store.GetBlock(parentID)
		if err != nil && !model.IsErrNotFound(err) {
			return err
		}
	}

	if parent == nil || parent.BoardID != boardID {
		return newInvalidBlockParentError(blockID, parentID)
	}
	return nil
}

// newInvalidBlockParentError must not differ between a missing parent and a
// parent on another board, so the response does not reveal whether it exists.
func newInvalidBlockParentError(blockID, parentID string) error {
	return model.NewErrBadRequest(fmt.Sprintf("invalid parent %s for block %s", parentID, blockID))
}

func (a *App) InsertBlock(block *model.Block, modifiedByID string) error {
	return a.InsertBlockAndNotify(block, modifiedByID, false)
}

func (a *App) InsertBlockAndNotify(block *model.Block, modifiedByID string, disableNotify bool) error {
	board, bErr := a.store.GetBoard(block.BoardID)
	if bErr != nil {
		return bErr
	}

	if err := a.validateFileRefsInFields(board.TeamID, block.BoardID, block.ID, block.Fields); err != nil {
		return err
	}

	if err := a.validateBlockParent(block.BoardID, block.ID, block.ParentID, nil); err != nil {
		return err
	}

	err := a.store.InsertBlock(block, modifiedByID)
	if err == nil {
		a.blockChangeNotifier.Enqueue(func() error {
			a.wsAdapter.BroadcastBlockChange(board.TeamID, block)
			a.metrics.IncrementBlocksInserted(1)
			a.webhook.NotifyUpdate(block)
			if !disableNotify {
				a.notifyBlockChanged(notify.Add, block, nil, modifiedByID)
			}
			return nil
		})
	}

	return err
}

func (a *App) InsertBlocks(blocks []*model.Block, modifiedByID string) ([]*model.Block, error) {
	return a.InsertBlocksAndNotify(blocks, modifiedByID, false)
}

func (a *App) InsertBlocksAndNotify(blocks []*model.Block, modifiedByID string, disableNotify bool) ([]*model.Block, error) {
	if len(blocks) == 0 {
		return []*model.Block{}, nil
	}

	// all blocks must belong to the same board
	boardID := blocks[0].BoardID
	for _, block := range blocks {
		if block.BoardID != boardID {
			return nil, ErrBlocksFromMultipleBoards
		}
	}

	board, err := a.store.GetBoard(boardID)
	if err != nil {
		return nil, err
	}

	// Reject blocks that reference files not belonging to this board.
	for _, block := range blocks {
		if err := a.validateFileRefsInFields(board.TeamID, boardID, block.ID, block.Fields); err != nil {
			return nil, err
		}
	}

	batch := make(map[string]*model.Block, len(blocks))
	for _, block := range blocks {
		batch[block.ID] = block
	}
	for _, block := range blocks {
		if err := a.validateBlockParent(boardID, block.ID, block.ParentID, batch); err != nil {
			return nil, err
		}
	}

	needsNotify := make([]*model.Block, 0, len(blocks))
	for i := range blocks {
		block := blocks[i]

		existingBlock, checkErr := a.store.GetBlock(block.ID)
		if checkErr != nil && !model.IsErrNotFound(checkErr) {
			return nil, checkErr
		}

		if existingBlock == nil && (block.Type == "image" || block.Type == "attachment") {
			fileIDsToRestore := extractFileIDsFromBlock(block)
			if len(fileIDsToRestore) > 0 {
				// Only restore files that were previously associated with this board
				// to prevent unauthorized restoration of files from other boards
				authorizedFileIDs, authErr := a.filterAuthorizedFilesForBoard(block.BoardID, fileIDsToRestore)
				if authErr != nil {
					a.logger.Error(
						"Failed to validate file authorization for block",
						mlog.String("block_id", block.ID),
						mlog.String("board_id", block.BoardID),
						mlog.Err(authErr),
					)
					authorizedFileIDs = []string{}
				}

				if len(authorizedFileIDs) > 0 {
					if restoreErr := a.store.RestoreFiles(authorizedFileIDs); restoreErr != nil {
						a.logger.Error(
							"Failed to restore files for block",
							mlog.String("block_id", block.ID),
							mlog.String("block_type", string(block.Type)),
							mlog.Err(restoreErr),
						)
					}
				} else if len(fileIDsToRestore) > 0 {
					a.logger.Warn(
						"File restoration blocked: files do not belong to this board",
						mlog.String("block_id", block.ID),
						mlog.String("board_id", block.BoardID),
						mlog.Int("file_count", len(fileIDsToRestore)),
					)
				}
			}
		}

		err := a.store.InsertBlock(block, modifiedByID)
		if err != nil {
			return nil, err
		}
		needsNotify = append(needsNotify, block)

		a.wsAdapter.BroadcastBlockChange(board.TeamID, block)
		a.metrics.IncrementBlocksInserted(1)
	}

	a.blockChangeNotifier.Enqueue(func() error {
		for _, b := range needsNotify {
			block := b
			a.webhook.NotifyUpdate(block)
			if !disableNotify {
				a.notifyBlockChanged(notify.Add, block, nil, modifiedByID)
			}
		}
		return nil
	})

	return blocks, nil
}

func (a *App) GetBlockByID(blockID string) (*model.Block, error) {
	return a.store.GetBlock(blockID)
}

func (a *App) DeleteBlock(blockID string, modifiedBy string) error {
	return a.DeleteBlockAndNotify(blockID, modifiedBy, false)
}

func (a *App) DeleteBlockAndNotify(blockID string, modifiedBy string, disableNotify bool) error {
	block, err := a.store.GetBlock(blockID)
	if err != nil {
		return err
	}

	board, err := a.store.GetBoard(block.BoardID)
	if err != nil {
		return err
	}

	if block == nil {
		// deleting non-existing block not considered an error
		return nil
	}

	err = a.store.DeleteBlock(blockID, modifiedBy)
	if err != nil {
		return err
	}

	a.blockChangeNotifier.Enqueue(func() error {
		a.wsAdapter.BroadcastBlockDelete(board.TeamID, blockID, block.BoardID)
		a.metrics.IncrementBlocksDeleted(1)
		if !disableNotify {
			a.notifyBlockChanged(notify.Delete, block, block, modifiedBy)
		}
		return nil
	})

	return nil
}

func (a *App) GetLastBlockHistoryEntry(blockID string) (*model.Block, error) {
	blocks, err := a.store.GetBlockHistory(blockID, model.QueryBlockHistoryOptions{Limit: 1, Descending: true})
	if err != nil {
		return nil, err
	}
	if len(blocks) == 0 {
		return nil, nil
	}
	return blocks[0], nil
}

func (a *App) UndeleteBlock(blockID string, modifiedBy string) (*model.Block, error) {
	blocks, err := a.store.GetBlockHistory(blockID, model.QueryBlockHistoryOptions{Limit: 1, Descending: true})
	if err != nil {
		return nil, err
	}

	if len(blocks) == 0 {
		// undeleting non-existing block not considered an error
		return nil, nil
	}

	err = a.store.UndeleteBlock(blockID, modifiedBy)
	if err != nil {
		return nil, err
	}

	block, err := a.store.GetBlock(blockID)
	if model.IsErrNotFound(err) {
		a.logger.Error("Error loading the block after a successful undelete, not propagating through websockets or notifications", mlog.String("blockID", blockID))
		return nil, err
	}
	if err != nil {
		return nil, err
	}

	board, err := a.store.GetBoard(block.BoardID)
	if err != nil {
		return nil, err
	}

	a.blockChangeNotifier.Enqueue(func() error {
		a.wsAdapter.BroadcastBlockChange(board.TeamID, block)
		a.metrics.IncrementBlocksInserted(1)
		a.webhook.NotifyUpdate(block)
		a.notifyBlockChanged(notify.Add, block, nil, modifiedBy)

		return nil
	})

	return block, nil
}

func (a *App) GetBlockCountsByType() (map[string]int64, error) {
	return a.store.GetBlockCountsByType()
}

func (a *App) GetBlocksForBoard(boardID string) ([]*model.Block, error) {
	return a.store.GetBlocksForBoard(boardID)
}

func (a *App) notifyBlockChanged(action notify.Action, block *model.Block, oldBlock *model.Block, modifiedByID string) {
	// don't notify if notifications service disabled, or block change is generated via system user.
	if a.notifications == nil || modifiedByID == model.SystemUserID {
		return
	}

	// find card and board for the changed block.
	board, card, err := a.getBoardAndCard(block)
	if err != nil {
		a.logger.Error("Error notifying for block change; cannot determine board or card", mlog.Err(err))
		return
	}

	boardMember, _ := a.GetMemberForBoard(board.ID, modifiedByID)
	if boardMember == nil {
		// create temporary guest board member
		boardMember = &model.BoardMember{
			BoardID: board.ID,
			UserID:  modifiedByID,
		}
	}

	evt := notify.BlockChangeEvent{
		Action:       action,
		TeamID:       board.TeamID,
		Board:        board,
		Card:         card,
		BlockChanged: block,
		BlockOld:     oldBlock,
		ModifiedBy:   boardMember,
	}
	a.notifications.BlockChanged(evt)
}

const (
	maxSearchDepth = 50
)

// getBoardAndCard returns the first parent of type `card` its board for the specified block.
// `board` and/or `card` may return nil without error if the block does not belong to a board or card.
func (a *App) getBoardAndCard(block *model.Block) (board *model.Board, card *model.Block, err error) {
	board, err = a.store.GetBoard(block.BoardID)
	if err != nil {
		return board, card, err
	}

	var count int // don't let invalid blocks hierarchy cause infinite loop.
	iter := block
	for {
		count++
		if card == nil && iter.Type == model.TypeCard {
			card = iter
		}

		if iter.ParentID == "" || (board != nil && card != nil) || count > maxSearchDepth {
			break
		}

		iter, err = a.store.GetBlock(iter.ParentID)
		if model.IsErrNotFound(err) {
			return board, card, nil
		}
		if err != nil {
			return board, card, err
		}
		if iter == nil || iter.BoardID != block.BoardID {
			return board, card, nil
		}
	}
	return board, card, nil
}

// extractFileIDsFromBlock extracts file IDs from image and attachment blocks.
func extractFileIDsFromBlock(block *model.Block) []string {
	fileIDsToRestore := make([]string, 0, 2)

	if fileIDVal, exists := block.Fields["fileId"]; exists {
		if fileIDStr, ok := fileIDVal.(string); ok && fileIDStr != "" {
			fileID := utils.RetrieveFileIDFromBlockFieldStorage(fileIDStr)
			if fileID != "" {
				fileIDsToRestore = append(fileIDsToRestore, fileID)
			}
		}
	}

	return fileIDsToRestore
}

// filterAuthorizedFilesForBoard filters the provided file IDs to only include files
// that were previously associated with blocks on the specified board. This prevents
// unauthorized restoration of files from other boards that the user doesn't have access to.
func (a *App) filterAuthorizedFilesForBoard(boardID string, fileIDs []string) ([]string, error) {
	if len(fileIDs) == 0 {
		return []string{}, nil
	}

	boardFileIDs := make(map[string]bool)

	historyBlocks, err := a.store.GetBlockHistoryDescendants(boardID, model.QueryBlockHistoryOptions{})
	if err != nil {
		return nil, fmt.Errorf("failed to query block history for board %s: %w", boardID, err)
	}

	for _, block := range historyBlocks {
		if block.Type != model.TypeImage && block.Type != model.TypeAttachment {
			continue
		}

		if fileID, ok := block.Fields[model.BlockFieldFileId].(string); ok && fileID != "" {
			cleanFileID := utils.RetrieveFileIDFromBlockFieldStorage(fileID)
			if cleanFileID != "" {
				boardFileIDs[cleanFileID] = true
			}
		}
	}

	authorizedFileIDs := make([]string, 0, len(fileIDs))
	for _, fileID := range fileIDs {
		if boardFileIDs[fileID] {
			authorizedFileIDs = append(authorizedFileIDs, fileID)
		}
	}

	return authorizedFileIDs, nil
}
