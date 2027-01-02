// Copyright (c) 2020-present Mattermost, Inc. All Rights Reserved.
// See LICENSE.txt for license information.

package model

// BoardsActiveUsers holds the number of distinct users who changed Boards content
// in the last 1, 7 and 30 days.
type BoardsActiveUsers struct {
	Daily   int64
	Weekly  int64
	Monthly int64
}
