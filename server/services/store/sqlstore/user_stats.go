// Copyright (c) 2020-present Mattermost, Inc. All Rights Reserved.
// See LICENSE.txt for license information.

package sqlstore

import (
	"fmt"
	"time"

	sq "github.com/Masterminds/squirrel"

	"github.com/mattermost/mattermost-plugin-boards/server/model"
	"github.com/mattermost/mattermost-plugin-boards/server/utils"
)

// The history tables have no index on update_at, so these queries can be slow on large servers.
const userStatsQueryTimeout = 15 * time.Second

// setStatementTimeout limits how long each query in the transaction can run. The plugin's
// database driver ignores contexts, so the limit has to be set in the database.
func (s *SQLStore) setStatementTimeout(tx sq.BaseRunner, timeout time.Duration) error {
	if s.dbType != model.PostgresDBType {
		return nil
	}
	_, err := tx.Exec(fmt.Sprintf("SET LOCAL statement_timeout = %d", timeout.Milliseconds()))
	return err
}

// getBoardMemberUserCount returns the number of active, non-bot users who are explicit members
// of at least one board. Access through a linked channel is not included.
func (s *SQLStore) getBoardMemberUserCount(db sq.BaseRunner) (int64, error) {
	if err := s.setStatementTimeout(db, userStatsQueryTimeout); err != nil {
		return 0, err
	}

	// Deleting a board keeps its members, so join on boards to leave them out.
	query := s.getQueryBuilder(db).
		Select("COUNT(DISTINCT bm.user_id)").
		From(s.tablePrefix + "board_members AS bm").
		Join(s.tablePrefix + "boards AS bd ON bd.id = bm.board_id").
		Join("Users AS u ON u.id = bm.user_id").
		LeftJoin("Bots AS b ON b.UserId = u.id").
		Where(sq.Eq{
			"bd.delete_at":   0,
			"bd.is_template": false,
			"u.DeleteAt":     0,
			"b.UserId":       nil,
		})

	var count int64
	if err := query.QueryRow().Scan(&count); err != nil {
		return 0, err
	}

	return count, nil
}

// getBoardsActiveUsers returns how many active, non-bot users created, edited or deleted
// boards or blocks recently. All periods are counted in one pass over the history tables.
func (s *SQLStore) getBoardsActiveUsers(db sq.BaseRunner) (*model.BoardsActiveUsers, error) {
	if err := s.setStatementTimeout(db, userStatsQueryTimeout); err != nil {
		return nil, err
	}

	now := time.Now()
	dayAgo := utils.GetMillisForTime(now.AddDate(0, 0, -1))
	weekAgo := utils.GetMillisForTime(now.AddDate(0, 0, -7))
	monthAgo := utils.GetMillisForTime(now.AddDate(0, 0, -30))

	recentChanges := func(table string) sq.SelectBuilder {
		return sq.Select("modified_by", "update_at").
			From(s.tablePrefix + table).
			Where(sq.Gt{"update_at": monthAgo})
	}
	changes := recentChanges("blocks_history").
		SuffixExpr(sq.Expr("UNION ALL ?", recentChanges("boards_history")))
	lastChanges := sq.Select("modified_by", "MAX(update_at) AS last_change_at").
		FromSelect(changes, "changes").
		GroupBy("modified_by")

	query := s.getQueryBuilder(db).
		Select().
		Column("COUNT(CASE WHEN lc.last_change_at > ? THEN 1 END)", dayAgo).
		Column("COUNT(CASE WHEN lc.last_change_at > ? THEN 1 END)", weekAgo).
		Column("COUNT(*)").
		FromSelect(lastChanges, "lc").
		Join("Users AS u ON u.id = lc.modified_by").
		LeftJoin("Bots AS b ON b.UserId = u.id").
		Where(sq.Eq{
			"u.DeleteAt": 0,
			"b.UserId":   nil,
		})

	var users model.BoardsActiveUsers
	if err := query.QueryRow().Scan(&users.Daily, &users.Weekly, &users.Monthly); err != nil {
		return nil, err
	}

	return &users, nil
}
