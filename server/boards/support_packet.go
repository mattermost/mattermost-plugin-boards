// Copyright (c) 2020-present Mattermost, Inc. All Rights Reserved.
// See LICENSE.txt for license information.

package boards

import (
	"path/filepath"

	multierror "github.com/hashicorp/go-multierror"
	"github.com/pkg/errors"
	yaml "gopkg.in/yaml.v3"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
	"github.com/mattermost/mattermost/server/public/shared/mlog"
)

type SupportPacket struct {
	Version string `yaml:"version"`
	// The total number of boards.
	TotalBoards int64 `yaml:"total_boards"`
	// The number of active boards.
	ActiveBoards int64 `yaml:"active_boards"`
	// The total number of cards.
	TotalCards int64 `yaml:"total_cards"`
	// The number of active cards.
	ActiveCards int64 `yaml:"active_cards"`
	// The number of users who are members of at least one board.
	BoardMembers *int64 `yaml:"board_members,omitempty"`
	// The number of users who changed Boards content in the last 1, 7 and 30 days.
	// Unlike the server's own active user stats, these don't count sessions.
	DailyActiveUsers   *int64 `yaml:"daily_active_users,omitempty"`
	WeeklyActiveUsers  *int64 `yaml:"weekly_active_users,omitempty"`
	MonthlyActiveUsers *int64 `yaml:"monthly_active_users,omitempty"`
}

func (b *BoardsApp) GenerateSupportData(_ *plugin.Context) ([]*model.FileData, error) {
	var result *multierror.Error

	boardCount, err := b.server.Store().GetBoardCount(true)
	if err != nil {
		result = multierror.Append(result, errors.Wrap(err, "failed to get total board count"))
	}
	activeBoardCount, err := b.server.Store().GetBoardCount(false)
	if err != nil {
		result = multierror.Append(result, errors.Wrap(err, "failed to get active board count"))
	}

	cardsCount, err := b.server.Store().GetCardsCount()
	if err != nil {
		result = multierror.Append(result, errors.Wrap(err, "failed to get total cards count"))
	}
	usedCardsCount, err := b.server.Store().GetUsedCardsCount()
	if err != nil {
		result = multierror.Append(result, errors.Wrap(err, "failed to get active cards count"))
	}

	diagnostics := SupportPacket{
		Version:      b.manifest.Version,
		TotalBoards:  boardCount,
		ActiveBoards: activeBoardCount,
		TotalCards:   cardsCount,
		ActiveCards:  usedCardsCount,
	}
	b.addUserStats(&diagnostics)

	body, err := yaml.Marshal(diagnostics)
	if err != nil {
		return nil, errors.Wrap(err, "failed to marshal diagnostics")
	}

	return []*model.FileData{{
		Filename: filepath.Join(b.manifest.Id, "diagnostics.yaml"),
		Body:     body,
	}}, result.ErrorOrNil()
}

// addUserStats leaves out stats that fail to load instead of returning an error, because the
// server drops the whole file when a plugin returns one.
func (b *BoardsApp) addUserStats(diagnostics *SupportPacket) {
	members, err := b.server.Store().GetBoardMemberUserCount()
	if err != nil {
		b.logger.Warn("Failed to get board member count for the Support Packet", mlog.Err(err))
	} else {
		diagnostics.BoardMembers = &members
	}

	activeUsers, err := b.server.Store().GetBoardsActiveUsers()
	if err != nil {
		b.logger.Warn("Failed to get active user counts for the Support Packet", mlog.Err(err))
	} else {
		diagnostics.DailyActiveUsers = &activeUsers.Daily
		diagnostics.WeeklyActiveUsers = &activeUsers.Weekly
		diagnostics.MonthlyActiveUsers = &activeUsers.Monthly
	}
}
