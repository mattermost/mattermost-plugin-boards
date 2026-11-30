// Copyright (c) 2020-present Mattermost, Inc. All Rights Reserved.
// See LICENSE.txt for license information.

package app

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"strings"

	"github.com/krolaw/zipstream"

	"github.com/mattermost/mattermost-plugin-boards/server/model"
	"github.com/mattermost/mattermost-plugin-boards/server/utils"

	"github.com/mattermost/mattermost/server/public/shared/mlog"
)

const (
	archiveVersion    = 2
	legacyFileBegin   = "{\"version\":1"
	importMaxFileSize = 1024 * 1024 * 70
)

var (
	errBlockIsNotABoard   = errors.New("block is not a board")
	errSizeLimitExceeded  = errors.New("size limit exceeded")
	errArchiveNotSeekable = errors.New("cannot import archive: reader must support seeking to validate boards")
)

// ImportArchive imports an archive containing zero or more boards, plus all
// associated content, including cards, content blocks, views, and images.
//
// Archives are ZIP files containing a `version.json` file and zero or more
// directories, each containing a `board.jsonl` and zero or more image files.
func (a *App) ImportArchive(r io.Reader, opt model.ImportArchiveOptions) error {
	// When a board validator is provided, authorize every board in the archive
	// before persisting anything. The archive is imported as a stream that
	// commits board-by-board, so validation runs as a dedicated first pass and
	// the reader is rewound before the real import.
	if opt.BoardValidator != nil {
		if err := a.validateArchiveBoards(r, opt); err != nil {
			return err
		}
		seeker, ok := r.(io.Seeker)
		if !ok {
			return errArchiveNotSeekable
		}
		if _, err := seeker.Seek(0, io.SeekStart); err != nil {
			return fmt.Errorf("cannot rewind archive after board validation: %w", err)
		}
	}

	return a.importArchive(r, opt)
}

// validateArchiveBoards authorizes every board contained in the archive without
// persisting anything, so a single rejected board aborts the whole import
// before any board is created.
func (a *App) validateArchiveBoards(r io.Reader, opt model.ImportArchiveOptions) error {
	br := bufio.NewReader(r)
	peek, err := br.Peek(len(legacyFileBegin))
	if err == nil && string(peek) == legacyFileBegin {
		bab, _, parseErr := a.parseBoardsAndBlocks(br, opt)
		if parseErr != nil {
			return parseErr
		}
		return validateImportedBoards(bab.Boards, opt.BoardValidator)
	}

	zr := zipstream.NewReader(br)
	for {
		hdr, err := zr.Next()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}

		dir, filename := filepath.Split(hdr.Name)
		if filename != "board.jsonl" {
			continue
		}

		bab, _, parseErr := a.parseBoardsAndBlocks(zr, opt)
		if parseErr != nil {
			return fmt.Errorf("cannot import board %s: %w", path.Clean(dir), parseErr)
		}
		if err := validateImportedBoards(bab.Boards, opt.BoardValidator); err != nil {
			return err
		}
	}
}

func (a *App) importArchive(r io.Reader, opt model.ImportArchiveOptions) error {
	// peek at the first bytes to see if this is a legacy archive format
	br := bufio.NewReader(r)
	peek, err := br.Peek(len(legacyFileBegin))
	if err == nil && string(peek) == legacyFileBegin {
		a.logger.Debug("importing legacy archive")
		_, errImport := a.ImportBoardJSONL(br, opt)

		return errImport
	}

	zr := zipstream.NewReader(br)

	boardMap := make(map[string]*model.Board) // maps old board ids to new
	fileMap := make(map[string]string)        // maps old fileIds to new

	for {
		hdr, err := zr.Next()
		if err != nil {
			if errors.Is(err, io.EOF) {
				a.fixImagesAttachments(boardMap, fileMap, opt.TeamID, opt.ModifiedBy)
				a.logger.Debug("import archive - done", mlog.Int("boards_imported", len(boardMap)))
				return nil
			}
			return err
		}

		dir, filename := filepath.Split(hdr.Name)
		dir = path.Clean(dir)

		maxEntry := a.effectiveArchiveEntryMaxSize()

		switch filename {
		case "version.json":
			ver, errVer := parseVersionFile(zr, maxEntry)
			if errVer != nil {
				return errVer
			}
			if ver != archiveVersion {
				return model.NewErrUnsupportedArchiveVersion(ver, archiveVersion)
			}
		case "board.jsonl":
			board, err := a.ImportBoardJSONL(zr, opt)
			if err != nil {
				return fmt.Errorf("cannot import board %s: %w", dir, err)
			}
			boardMap[dir] = board
		default:
			// import file/image;  dir is the old board id

			board, ok := boardMap[dir]
			if !ok {
				a.logger.Warn("skipping orphan image in archive",
					mlog.String("dir", dir),
					mlog.String("filename", filename),
				)
				if err := discardLimited(zr, maxEntry); err != nil {
					return fmt.Errorf("cannot skip orphan file %s: %w", filename, err)
				}
				continue
			}
			fileReader := newLimitedReader(zr, maxEntry)
			bufferedReader := bufio.NewReader(fileReader)
			if _, peekErr := bufferedReader.Peek(1); errors.Is(peekErr, io.EOF) {
				// Some storage backends (e.g. Azure Blob) cannot store empty
				// files, and an empty image or attachment has no content to
				// show, so skip it rather than failing the whole import.
				// Blocks that reference it are imported without the file.
				a.logger.Warn("skipping empty file in archive",
					mlog.String("boardID", board.ID),
					mlog.String("filename", filename),
				)
				continue
			}
			newFileName, err := a.SaveFile(bufferedReader, opt.TeamID, board.ID, filename, board.IsTemplate)
			if err != nil {
				return fmt.Errorf("cannot import file %s for board %s: %w", filename, dir, err)
			}
			if limitedReaderExceeded(fileReader) {
				filePath, pathErr := getDestinationFilePath(board.IsTemplate, opt.TeamID, board.ID, newFileName)
				if pathErr == nil {
					if removeErr := a.filesBackend.RemoveFile(filePath); removeErr != nil {
						a.logger.Warn("failed to remove oversized import file",
							mlog.String("path", filePath),
							mlog.Err(removeErr),
						)
					}
				}
				return fmt.Errorf("cannot import file %s for board %s: %w", filename, dir, errSizeLimitExceeded)
			}
			fileMap[filename] = newFileName

			a.logger.Debug("import archive file",
				mlog.String("TeamID", opt.TeamID),
				mlog.String("boardID", board.ID),
				mlog.String("filename", filename),
				mlog.String("newFileName", newFileName),
			)
		}
	}
}

// resolveArchiveBlockParents points views and cards whose parent is not in the
// archive at their board, and drops other such blocks and their descendants, so
// the rest of the archive can still be imported.
func (a *App) resolveArchiveBlockParents(bab *model.BoardsAndBlocks) {
	removed := make(map[string]bool)
	for _, block := range blocksWithUnresolvedParent(bab) {
		if block.Type == model.TypeView || block.Type == model.TypeCard {
			block.ParentID = block.BoardID
			continue
		}
		removed[block.ID] = true
	}
	if len(removed) == 0 {
		return
	}

	for changed := true; changed; {
		changed = false
		for _, block := range bab.Blocks {
			if !removed[block.ID] && removed[block.ParentID] {
				removed[block.ID] = true
				changed = true
			}
		}
	}

	kept := make([]*model.Block, 0, len(bab.Blocks))
	for _, block := range bab.Blocks {
		if removed[block.ID] {
			a.logger.Debug("skipping block with invalid parent in archive",
				mlog.String("boardID", block.BoardID),
				mlog.String("blockID", block.ID),
				mlog.String("parentID", block.ParentID),
			)
			continue
		}
		kept = append(kept, block)
	}
	a.logger.Warn("skipped blocks with invalid parents in archive",
		mlog.Int("count", len(bab.Blocks)-len(kept)),
	)
	bab.Blocks = kept
}

// validateImportedBoards runs the optional authorization callback against every
// board parsed from an archive, aborting the import if any board is rejected.
func validateImportedBoards(boards []*model.Board, validator model.BoardValidator) error {
	if validator == nil {
		return nil
	}
	for _, board := range boards {
		if err := validator(board); err != nil {
			return err
		}
	}
	return nil
}

// Update image and attachment blocks.
func (a *App) fixImagesAttachments(boardMap map[string]*model.Board, fileMap map[string]string, teamID string, userID string) {
	for _, board := range boardMap {
		if board.IsTemplate {
			continue
		}

		opts := model.QueryBlocksOptions{
			BoardID: board.ID,
		}
		newBlocks, err := a.store.GetBlocks(opts)
		if err != nil {
			a.logger.Info("cannot retrieve imported blocks for board", mlog.String("BoardID", board.ID), mlog.Err(err))
			return
		}

		blockIDs := make([]string, 0)
		blockPatches := make([]model.BlockPatch, 0)
		for _, block := range newBlocks {
			if block.Type == "image" || block.Type == "attachment" {
				fieldName := "fileId"
				oldID, ok := block.Fields[fieldName].(string)
				if !ok || oldID == "" {
					continue
				}
				blockIDs = append(blockIDs, block.ID)

				blockPatches = append(blockPatches, model.BlockPatch{
					UpdatedFields: map[string]interface{}{
						fieldName: fileMap[oldID],
					},
				})
			}
		}

		if len(blockIDs) > 0 {
			blockPatchBatch := model.BlockPatchBatch{BlockIDs: blockIDs, BlockPatches: blockPatches}
			err = a.PatchBlocks(teamID, &blockPatchBatch, userID)
			if err != nil {
				a.logger.Info("Error patching blocks for image import", mlog.Err(err))
			}
		}
	}
}

// parseBoardsAndBlocks parses a JSONL file describing one board into its boards,
// blocks, and members without persisting anything.
func (a *App) parseBoardsAndBlocks(r io.Reader, opt model.ImportArchiveOptions) (*model.BoardsAndBlocks, []*model.BoardMember, error) {
	// TODO: Stream this once `model.GenerateBlockIDs` can take a stream of blocks.
	//       We don't want to load the whole file in memory, even though it's a single board.
	boardsAndBlocks := &model.BoardsAndBlocks{
		Blocks: make([]*model.Block, 0, 10),
		Boards: make([]*model.Board, 0, 10),
	}
	lineReader := &io.LimitedReader{R: r, N: importMaxFileSize + 1}
	scanner := bufio.NewScanner(lineReader)

	userID := opt.ModifiedBy
	now := utils.GetMillis()
	var boardID string
	var boardMembers []*model.BoardMember

	lineNum := 1
	firstLine := true
	for scanner.Scan() {
		if lineReader.N <= 0 {
			return nil, nil, fmt.Errorf("error parsing archive line %d: %w", lineNum, errSizeLimitExceeded)
		}

		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) != 0 {
			var skip bool
			if firstLine {
				// first line might be a header tag (old archive format)
				if strings.HasPrefix(string(line), legacyFileBegin) {
					skip = true
				}
			}

			if !skip {
				var archiveLine model.ArchiveLine
				if err := json.Unmarshal(line, &archiveLine); err != nil {
					return nil, nil, fmt.Errorf("error parsing archive line %d: %w", lineNum, err)
				}

				// first line must be a board
				if firstLine && archiveLine.Type == "block" {
					archiveLine.Type = "board_block"
				}

				switch archiveLine.Type {
				case "board":
					var board model.Board
					if err2 := json.Unmarshal(archiveLine.Data, &board); err2 != nil {
						return nil, nil, fmt.Errorf("invalid board in archive line %d: %w", lineNum, err2)
					}
					board.ModifiedBy = userID
					board.UpdateAt = now
					board.TeamID = opt.TeamID
					if err := a.validateBoardForImport(userID, opt.TeamID, &board); err != nil {
						return nil, nil, err
					}
					boardsAndBlocks.Boards = append(boardsAndBlocks.Boards, &board)
					boardID = board.ID
				case "board_block":
					// legacy archives encoded boards as blocks; we need to convert them to real boards.
					var block *model.Block
					if err2 := json.Unmarshal(archiveLine.Data, &block); err2 != nil {
						return nil, nil, fmt.Errorf("invalid board block in archive line %d: %w", lineNum, err2)
					}
					block.ModifiedBy = userID
					block.UpdateAt = now
					board, err := a.blockToBoard(block, opt)
					if err != nil {
						return nil, nil, fmt.Errorf("cannot convert archive line %d to board: %w", lineNum, err)
					}
					if err := a.validateBoardForImport(userID, opt.TeamID, board); err != nil {
						return nil, nil, err
					}
					boardsAndBlocks.Boards = append(boardsAndBlocks.Boards, board)
					boardID = board.ID
				case "block":
					var block *model.Block
					if err2 := json.Unmarshal(archiveLine.Data, &block); err2 != nil {
						return nil, nil, fmt.Errorf("invalid block in archive line %d: %w", lineNum, err2)
					}
					block.NormalizeLegacyFileFields()
					if err := block.IsValidForImport(); err != nil {
						return nil, nil, err
					}
					block.ModifiedBy = userID
					block.UpdateAt = now
					block.BoardID = boardID
					boardsAndBlocks.Blocks = append(boardsAndBlocks.Blocks, block)
				case "boardMember":
					var boardMember *model.BoardMember
					if err2 := json.Unmarshal(archiveLine.Data, &boardMember); err2 != nil {
						return nil, nil, fmt.Errorf("invalid board Member in archive line %d: %w", lineNum, err2)
					}
					boardMembers = append(boardMembers, boardMember)
				default:
					return nil, nil, model.NewErrUnsupportedArchiveLineType(lineNum, archiveLine.Type)
				}
				firstLine = false
			}
		}
	}

	if errRead := scanner.Err(); errRead != nil {
		return nil, nil, fmt.Errorf("error reading archive line %d: %w", lineNum, errRead)
	}

	return boardsAndBlocks, boardMembers, nil
}

// ImportBoardJSONL imports a JSONL file containing blocks for one board. The resulting
// board id is returned. Board authorization is expected to have already run via
// ImportArchive; this persists the parsed board without re-validating it.
func (a *App) ImportBoardJSONL(r io.Reader, opt model.ImportArchiveOptions) (*model.Board, error) {
	boardsAndBlocks, boardMembers, err := a.parseBoardsAndBlocks(r, opt)
	if err != nil {
		return nil, err
	}

	// loop to remove the people how are not part of the team and system
	for i := len(boardMembers) - 1; i >= 0; i-- {
		if _, getErr := a.GetUser(boardMembers[i].UserID); getErr != nil {
			boardMembers = append(boardMembers[:i], boardMembers[i+1:]...)
		}
	}

	a.fixBoardsandBlocks(boardsAndBlocks, opt)

	boardsAndBlocks, err = model.GenerateBoardsAndBlocksIDs(boardsAndBlocks, a.logger)
	if err != nil {
		return nil, fmt.Errorf("error generating archive block IDs: %w", err)
	}

	a.resolveArchiveBlockParents(boardsAndBlocks)

	boardsAndBlocks, err = a.CreateBoardsAndBlocks(boardsAndBlocks, opt.ModifiedBy, false)
	if err != nil {
		return nil, fmt.Errorf("error inserting archive blocks: %w", err)
	}

	if err := a.addUserToNewBoard(boardsAndBlocks, opt, boardMembers); err != nil {
		return nil, err
	}

	// find new board id
	for _, board := range boardsAndBlocks.Boards {
		return board, nil
	}
	return nil, fmt.Errorf("missing board in archive: %w", model.ErrInvalidBoardBlock)
}

func (a *App) addUserToNewBoard(boardsAndBlocks *model.BoardsAndBlocks, opt model.ImportArchiveOptions, boardMembers []*model.BoardMember) error {
	// add users to all the new boards (if not the fake system user).
	for _, board := range boardsAndBlocks.Boards {
		// make sure an admin user gets added
		adminMember := &model.BoardMember{
			BoardID:     board.ID,
			UserID:      opt.ModifiedBy,
			SchemeAdmin: true,
		}
		if _, err2 := a.AddMemberToBoard(adminMember); err2 != nil {
			return fmt.Errorf("cannot add adminMember to board: %w", err2)
		}
		for _, boardMember := range boardMembers {
			bm := &model.BoardMember{
				BoardID:         board.ID,
				UserID:          boardMember.UserID,
				Roles:           boardMember.Roles,
				MinimumRole:     boardMember.MinimumRole,
				SchemeAdmin:     false,
				SchemeEditor:    boardMember.SchemeEditor,
				SchemeCommenter: boardMember.SchemeCommenter,
				SchemeViewer:    boardMember.SchemeViewer,
				Synthetic:       boardMember.Synthetic,
			}
			if _, err2 := a.AddMemberToBoard(bm); err2 != nil {
				return fmt.Errorf("cannot add member to board: %w", err2)
			}
		}
	}
	return nil
}

// fixBoardsandBlocks allows the caller of `ImportArchive` to modify or filters boards and blocks being
// imported via callbacks.
func (a *App) fixBoardsandBlocks(boardsAndBlocks *model.BoardsAndBlocks, opt model.ImportArchiveOptions) {
	if opt.BlockModifier == nil && opt.BoardModifier == nil {
		return
	}

	modInfoCache := make(map[string]interface{})
	modBoards := make([]*model.Board, 0, len(boardsAndBlocks.Boards))
	modBlocks := make([]*model.Block, 0, len(boardsAndBlocks.Blocks))

	for _, board := range boardsAndBlocks.Boards {
		b := *board
		if opt.BoardModifier != nil && !opt.BoardModifier(&b, modInfoCache) {
			a.logger.Debug("skipping insert board per board modifier",
				mlog.String("boardID", board.ID),
			)
			continue
		}
		modBoards = append(modBoards, &b)
	}

	for _, block := range boardsAndBlocks.Blocks {
		b := block
		if opt.BlockModifier != nil && !opt.BlockModifier(b, modInfoCache) {
			a.logger.Debug("skipping insert block per block modifier",
				mlog.String("blockID", block.ID),
			)
			continue
		}
		modBlocks = append(modBlocks, b)
	}

	boardsAndBlocks.Boards = modBoards
	boardsAndBlocks.Blocks = modBlocks
}

// blockToBoard converts a `model.Block` to `model.Board`. Legacy archive formats encode boards as blocks
// and need conversion during import.
func (a *App) blockToBoard(block *model.Block, opt model.ImportArchiveOptions) (*model.Board, error) {
	if block.Type != model.TypeBoard {
		return nil, errBlockIsNotABoard
	}

	board := &model.Board{
		ID:             block.ID,
		TeamID:         opt.TeamID,
		CreatedBy:      block.CreatedBy,
		ModifiedBy:     block.ModifiedBy,
		Type:           model.BoardTypePrivate,
		Title:          block.Title,
		CreateAt:       block.CreateAt,
		UpdateAt:       block.UpdateAt,
		DeleteAt:       block.DeleteAt,
		Properties:     make(map[string]interface{}),
		CardProperties: make([]map[string]interface{}, 0),
	}

	if icon, ok := stringValue(block.Fields, "icon"); ok {
		board.Icon = icon
	}
	if description, ok := stringValue(block.Fields, "description"); ok {
		board.Description = description
	}
	if showDescription, ok := boolValue(block.Fields, "showDescription"); ok {
		board.ShowDescription = showDescription
	}
	if isTemplate, ok := boolValue(block.Fields, "isTemplate"); ok {
		board.IsTemplate = isTemplate
	}
	if templateVer, ok := intValue(block.Fields, "templateVer"); ok {
		board.TemplateVersion = templateVer
	}
	if properties, ok := mapValue(block.Fields, "properties"); ok {
		board.Properties = properties
	}
	if cardProperties, ok := arrayMapsValue(block.Fields, "cardProperties"); ok {
		board.CardProperties = cardProperties
	}
	return board, nil
}

func stringValue(m map[string]interface{}, key string) (string, bool) {
	v, ok := m[key]
	if !ok {
		return "", false
	}
	s, ok := v.(string)
	if !ok {
		return "", false
	}
	return s, true
}

func boolValue(m map[string]interface{}, key string) (bool, bool) {
	v, ok := m[key]
	if !ok {
		return false, false
	}
	b, ok := v.(bool)
	if !ok {
		return false, false
	}
	return b, true
}

func intValue(m map[string]interface{}, key string) (int, bool) {
	v, ok := m[key]
	if !ok {
		return 0, false
	}
	i, ok := v.(int)
	if !ok {
		return 0, false
	}
	return i, true
}

func mapValue(m map[string]interface{}, key string) (map[string]interface{}, bool) {
	v, ok := m[key]
	if !ok {
		return nil, false
	}
	mm, ok := v.(map[string]interface{})
	if !ok {
		return nil, false
	}
	return mm, true
}

func arrayMapsValue(m map[string]interface{}, key string) ([]map[string]interface{}, bool) {
	v, ok := m[key]
	if !ok {
		return nil, false
	}
	ai, ok := v.([]interface{})
	if !ok {
		return nil, false
	}

	arr := make([]map[string]interface{}, 0, len(ai))
	for _, mi := range ai {
		mm, ok := mi.(map[string]interface{})
		if !ok {
			return nil, false
		}
		arr = append(arr, mm)
	}
	return arr, true
}

func newLimitedReader(r io.Reader, limit int64) *io.LimitedReader {
	return &io.LimitedReader{R: r, N: limit + 1}
}

func limitedReaderExceeded(lr *io.LimitedReader) bool {
	return lr.N <= 0
}

func (a *App) effectiveArchiveEntryMaxSize() int64 {
	maxEntry := int64(importMaxFileSize)
	if a.config != nil {
		if cfgMax := a.config.MaxFileSize; cfgMax > 0 && cfgMax < maxEntry {
			maxEntry = cfgMax
		}
	}
	return maxEntry
}

func parseVersionFile(r io.Reader, maxSize int64) (int, error) {
	lr := newLimitedReader(r, maxSize)
	file, err := io.ReadAll(lr)
	if err != nil {
		return 0, fmt.Errorf("cannot read version.json: %w", err)
	}
	if limitedReaderExceeded(lr) {
		return 0, fmt.Errorf("cannot read version.json: %w", errSizeLimitExceeded)
	}

	var header model.ArchiveHeader
	if err := json.Unmarshal(file, &header); err != nil {
		return 0, fmt.Errorf("cannot parse version.json: %w", err)
	}
	return header.Version, nil
}

func discardLimited(r io.Reader, limit int64) error {
	lr := newLimitedReader(r, limit)
	if _, err := io.Copy(io.Discard, lr); err != nil {
		return err
	}
	if limitedReaderExceeded(lr) {
		return errSizeLimitExceeded
	}
	return nil
}
