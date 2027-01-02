// Copyright (c) 2020-present Mattermost, Inc. All Rights Reserved.
// See LICENSE.txt for license information.

package sqlstore

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSetStatementTimeout(t *testing.T) {
	store, tearDown := SetupTests(t)
	defer tearDown()
	sqlStore, ok := store.(*SQLStore)
	require.True(t, ok)

	tx, err := sqlStore.db.Begin()
	require.NoError(t, err)
	require.NoError(t, sqlStore.setStatementTimeout(tx, 50*time.Millisecond))
	_, err = tx.Exec("SELECT pg_sleep(5)")
	require.ErrorContains(t, err, "statement timeout")
	require.NoError(t, tx.Rollback())

	// The limit ends with the transaction.
	_, err = sqlStore.db.Exec("SELECT pg_sleep(0.1)")
	require.NoError(t, err)
}
