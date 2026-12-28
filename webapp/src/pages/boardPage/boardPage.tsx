// Copyright (c) 2020-present Mattermost, Inc. All Rights Reserved.
// See LICENSE.txt for license information.

import React, {useEffect, useRef, useState, useMemo, useCallback} from 'react'
import {batch} from 'react-redux'
import {FormattedMessage, useIntl} from 'react-intl'
import {generatePath, useRouteMatch, useHistory} from 'react-router-dom'

import Workspace from '../../components/workspace'
import VersionMessage from '../../components/messages/versionMessage'
import octoClient from '../../octoClient'
import {Subscription, WSClient} from '../../wsclient'
import {Utils} from '../../utils'
import {useWebsockets} from '../../hooks/websockets'
import {IUser} from '../../user'
import {Block} from '../../blocks/block'
import {ContentBlock} from '../../blocks/contentBlock'
import {CommentBlock} from '../../blocks/commentBlock'
import {AttachmentBlock} from '../../blocks/attachmentBlock'
import {Board, BoardMember} from '../../blocks/board'
import {BoardView} from '../../blocks/boardView'
import {Card} from '../../blocks/card'
import {
    updateBoards,
    updateMembersEnsuringBoardsAndUsers,
    getCurrentBoard,
    getCurrentBoardId,
    setCurrent as setCurrentBoard,
    fetchBoardMembers,
    addMyBoardMemberships,
} from '../../store/boards'
import {getCurrentViewId, setCurrent as setCurrentView, updateViews} from '../../store/views'
import ConfirmationDialog from '../../components/confirmationDialogBox'
import {initialLoad, initialReadOnlyLoad, loadBoardData} from '../../store/initialLoad'
import {useAppSelector, useAppDispatch} from '../../store/hooks'
import {setTeam} from '../../store/teams'
import {updateCards} from '../../store/cards'
import {updateComments} from '../../store/comments'
import {updateAttachments} from '../../store/attachments'
import {updateContents} from '../../store/contents'
import {
    fetchUserBlockSubscriptions,
    getMe,
    followBlock,
    unfollowBlock,
} from '../../store/users'
import {setGlobalError, getGlobalError} from '../../store/globalError'
import {ErrorId} from '../../errors'
import {UserSettings} from '../../userSettings'

import IconButton from '../../widgets/buttons/iconButton'
import CloseIcon from '../../widgets/icons/close'

import TelemetryClient, {TelemetryActions, TelemetryCategory} from '../../telemetry/telemetryClient'

import {Constants} from '../../constants'

import {getCategoryOfBoard, getHiddenBoardIDs, removeBoardsFromAllCategories} from '../../store/sidebar'

import SetWindowTitleAndIcon from './setWindowTitleAndIcon'
import TeamToBoardAndViewRedirect from './teamToBoardAndViewRedirect'
import UndoRedoHotKeys from './undoRedoHotKeys'
import BackwardCompatibilityQueryParamsRedirect from './backwardCompatibilityQueryParamsRedirect'
import WebsocketConnection from './websocketConnection'

import './boardPage.scss'

type Props = {
    readonly?: boolean
    new?: boolean
}

const applyBlockUpdates = (boardId: string, blocks: Block[], updates: Map<string, Block>): Block[] => {
    const merged = new Map(blocks.map((b) => [b.id, b]))
    updates.forEach((update) => {
        const block = merged.get(update.id)
        if (update.boardId === boardId && (!block || update.updateAt >= block.updateAt)) {
            merged.set(update.id, update)
        }
    })
    return Array.from(merged.values()).filter((b) => !b.deleteAt)
}

const BoardPage = (props: Props): React.JSX.Element => {
    const intl = useIntl()
    const activeBoardId = useAppSelector(getCurrentBoardId)
    const activeViewId = useAppSelector(getCurrentViewId)
    const currentBoard = useAppSelector(getCurrentBoard)
    const dispatch = useAppDispatch()
    const match = useRouteMatch<{boardId: string, viewId: string, cardId?: string, teamId?: string}>()
    const [mobileWarningClosed, setMobileWarningClosed] = useState(UserSettings.mobileWarningClosed)
    const teamId = match.params.teamId || UserSettings.lastTeamId || Constants.globalTeamId
    const viewId = match.params.viewId
    const me = useAppSelector<IUser|null>(getMe)
    const hiddenBoardIDs = useAppSelector(getHiddenBoardIDs)
    const category = useAppSelector(getCategoryOfBoard(activeBoardId))
    const [showJoinBoardDialog, setShowJoinBoardDialog] = useState<boolean>(false)
    const [boardWasLoaded, setBoardWasLoaded] = useState(false)
    const history = useHistory()
    // Tracks board IDs that were deleted via WS so the re-verify-access effect
    // doesn't call loadOrJoinBoard on a board that no longer exists.
    const deletedBoardIdsRef = useRef<Set<string>>(new Set())
    const globalError = useAppSelector<string>(getGlobalError)

    // if we're in a legacy route and not showing a shared board,
    // redirect to the new URL schema equivalent
    if (Utils.isFocalboardLegacy() && !props.readonly) {
        window.location.href = window.location.href.replace('/plugins/focalboard', '/boards')
    }

    // Load user's block subscriptions when workspace changes
    // block subscriptions are relevant only in plugin mode.
    if (Utils.isFocalboardPlugin()) {
        useEffect(() => {
            if (!me) {
                return
            }
            dispatch(fetchUserBlockSubscriptions(me!.id))
        }, [me?.id])
    }

    // TODO: Make this less brittle. This only works because this is the root render function
    useEffect(() => {
        UserSettings.lastTeamId = teamId
        octoClient.teamId = teamId
        dispatch(setTeam(teamId))
    }, [teamId])

    const loadAction: (boardId: string) => any = useMemo(() => {
        if (props.readonly) {
            return initialReadOnlyLoad
        }
        return () => initialLoad()
    }, [props.readonly])

    useWebsockets(teamId, (wsClient) => {
        // Block updates received while a reload is in flight, which its response may predate
        let updatesDuringReload: Map<string, Block> | null = null

        const incrementalBlockUpdate = (_: WSClient, blocks: Block[]) => {
            const teamBlocks = blocks
            blocks.forEach((b: Block) => updatesDuringReload?.set(b.id, b))

            batch(() => {
                dispatch(updateViews(teamBlocks.filter((b: Block) => b.type === 'view' || b.deleteAt !== 0) as BoardView[]))
                dispatch(updateCards(teamBlocks.filter((b: Block) => b.type === 'card' || b.deleteAt !== 0) as Card[]))
                dispatch(updateComments(teamBlocks.filter((b: Block) => b.type === 'comment' || b.deleteAt !== 0) as CommentBlock[]))
                dispatch(updateAttachments(teamBlocks.filter((b: Block) => b.type === 'attachment' || b.deleteAt !== 0) as AttachmentBlock[]))
                dispatch(updateContents(teamBlocks.filter((b: Block) => b.type !== 'card' && b.type !== 'view' && b.type !== 'board' && b.type !== 'comment' && b.type !== 'attachment') as ContentBlock[]))
            })
        }

        const incrementalBoardUpdate = (_: WSClient, boards: Board[]) => {
            // only takes into account the entities that belong to the team or the user boards
            const teamBoards = boards.filter((b: Board) => b.teamId === Constants.globalTeamId || b.teamId === teamId)
            const activeBoard = teamBoards.find((b: Board) => b.id === activeBoardId)
            dispatch(updateBoards(teamBoards))

            if (activeBoard) {
                dispatch(fetchBoardMembers({
                    teamId,
                    boardId: activeBoardId,
                }))
            }

            // remove boards from all categories if they are deleted
            const deletedBoardIds = teamBoards.filter((b: Board) => b.deleteAt && b.deleteAt !== 0).map((b) => b.id)
            if (deletedBoardIds.length > 0) {
                deletedBoardIds.forEach((id) => deletedBoardIdsRef.current.add(id))
                dispatch(removeBoardsFromAllCategories(deletedBoardIds))

                // If the currently viewed board was deleted, navigate to the team page so
                // TeamToBoardAndViewRedirect can redirect to the next available board or
                // show the template selector. Clear lastBoardId first so it doesn't
                // redirect back to the now-deleted board.
                if (activeBoardId && deletedBoardIds.includes(activeBoardId)) {
                    UserSettings.setLastBoardID(teamId, null)
                    const teamBasePath = match.path.split('/:boardId')[0]
                    history.push(generatePath(teamBasePath, {teamId}))
                }
            }
        }

        const incrementalBoardMemberUpdate = (_: WSClient, members: BoardMember[]) => {
            dispatch(updateMembersEnsuringBoardsAndUsers(members))

            if (me) {
                const myBoardMemberships = members.filter((boardMember) => boardMember.userId === me.id)
                dispatch(addMyBoardMemberships(myBoardMemberships))
            }
        }

        const reloadBlocks = async (boardId: string) => {
            const updates = new Map<string, Block>()
            updatesDuringReload = updates

            let blocks: Block[] = []
            try {
                blocks = await octoClient.getAllBlocks(boardId)
            } catch (e) {
                Utils.logError(`Failed to reload board ${boardId} after reconnecting: ${e}`)
            }

            // A newer reload started, or the user moved to another board
            if (updatesDuringReload !== updates) {
                return
            }
            updatesDuringReload = null

            // getAllBlocks returns an empty list on failure, which would clear the board
            if (blocks.length > 0) {
                dispatch(loadBoardData.fulfilled({blocks: applyBlockUpdates(boardId, blocks, updates)}, '', boardId))
            }
        }

        const dispatchLoadAction = () => {
            if (!match.params.boardId) return
            dispatch(loadAction(match.params.boardId))
            if (!props.readonly) {
                reloadBlocks(match.params.boardId)
            }
        }

        Utils.log('useWEbsocket adding onChange handler')
        wsClient.addOnChange(incrementalBlockUpdate, 'block')
        wsClient.addOnChange(incrementalBoardUpdate, 'board')
        wsClient.addOnChange(incrementalBoardMemberUpdate, 'boardMembers')
        wsClient.addOnReconnect(dispatchLoadAction)

        wsClient.setOnFollowBlock((_: WSClient, subscription: Subscription): void => {
            if (subscription.subscriberId === me?.id) {
                dispatch(followBlock(subscription))
            }
        })
        wsClient.setOnUnfollowBlock((_: WSClient, subscription: Subscription): void => {
            if (subscription.subscriberId === me?.id) {
                dispatch(unfollowBlock(subscription))
            }
        })

        return () => {
            Utils.log('useWebsocket cleanup')
            updatesDuringReload = null
            wsClient.removeOnChange(incrementalBlockUpdate, 'block')
            wsClient.removeOnChange(incrementalBoardUpdate, 'board')
            wsClient.removeOnChange(incrementalBoardMemberUpdate, 'boardMembers')
            wsClient.removeOnReconnect(dispatchLoadAction)
        }
    }, [me?.id, activeBoardId, match.params.boardId])

    const onConfirmJoin = async () => {
        if (me) {
            joinBoard(me, teamId, match.params.boardId, true)
            setShowJoinBoardDialog(false)
        }
    }

    const joinBoard = async (myUser: IUser, boardTeamId: string, boardId: string, allowAdmin: boolean) => {
        try {
            const member = await octoClient.joinBoard(boardId, allowAdmin)
            if (!member) {
                if (myUser.permissions?.find((s) => s === 'manage_system' || s === 'manage_team')) {
                    setShowJoinBoardDialog(true)
                    return
                }
                UserSettings.setLastBoardID(boardTeamId, null)
                UserSettings.setLastViewId(boardId, null)
                dispatch(setGlobalError('board-not-found'))
                return
            }
            const result: any = await dispatch(loadBoardData(boardId))
            if (result.type === loadBoardData.rejected.type) {
                return
            }
            if (result.payload?.blocks?.length > 0 && myUser.id) {
                UserSettings.setLastBoardID(boardTeamId, boardId)
            }
        } catch (error: unknown) {
            const err = error as {status?: number; message?: string}
            if (err?.status === 403 || err?.message === 'access-denied') {
                // Check if user is admin before redirecting to access denied page
                const isAdmin = myUser.permissions?.find((s) => s === 'manage_system' || s === 'manage_team')
                if (isAdmin) {
                    setShowJoinBoardDialog(true)
                    return
                }
                UserSettings.setLastBoardID(boardTeamId, null)
                UserSettings.setLastViewId(boardId, null)
                dispatch(setGlobalError(ErrorId.AccessDenied))
            } else {
                dispatch(setGlobalError('board-not-found'))
            }
        }
    }

    const loadOrJoinBoard = useCallback(async (myUser: IUser, boardTeamId: string, boardId: string) => {
        // and fetch its data
        const result: any = await dispatch(loadBoardData(boardId))
        if (result.type === loadBoardData.rejected.type) {
            if (result.error?.message === ErrorId.AccessDenied) {
                const isAdmin = myUser.permissions?.find((s) => s === 'manage_system' || s === 'manage_team')
                if (isAdmin) {
                    setShowJoinBoardDialog(true)
                    return
                }
                UserSettings.setLastBoardID(boardTeamId, null)
                UserSettings.setLastViewId(boardId, null)
                dispatch(setGlobalError(ErrorId.AccessDenied))
            }
            return
        }
        if (result.payload?.blocks?.length === 0 && myUser.id) {
            // getAllBlocks returns [] for both a deleted board (404) and a private board
            // the user hasn't joined yet. Verify the board actually exists before trying
            // to join — otherwise a deleted board triggers the "join private board" dialog
            // (admin) or "something went wrong" page (regular user).
            try {
                const status = await octoClient.probeBoard(boardId)
                if (status === 404) {
                    // Board was deleted — show the "Board not found" error page.
                    UserSettings.setLastBoardID(boardTeamId, null)
                    UserSettings.setLastViewId(boardId, null)
                    dispatch(setGlobalError(ErrorId.BoardNotFound))
                    return
                }
                if (status === 200 || status === 403) {
                    await joinBoard(myUser, boardTeamId, boardId, false)
                } else {
                    dispatch(setGlobalError(status === 401 ? ErrorId.NotLoggedIn : 'unknown'))
                    return
                }
            } catch (error: unknown) {
                // Error already handled in joinBoard
            }
        } else {
            // set board as most recently viewed board
            UserSettings.setLastBoardID(boardTeamId, boardId)
        }

        dispatch(fetchBoardMembers({
            teamId: boardTeamId,
            boardId,
        }))
    }, [])

    useEffect(() => {
        if (!match.params.boardId) return

        dispatch(loadAction(match.params.boardId))
        dispatch(setCurrentBoard(match.params.boardId))

        if (viewId !== Constants.globalTeamId) {
            // reset current, even if empty string
            dispatch(setCurrentView(viewId))
            if (viewId) {
                // don't reset per board if empty string
                UserSettings.setLastViewId(match.params.boardId, viewId)
            }
        }
    }, [teamId, match.params.boardId, viewId, me?.id])

    useEffect(() => {
        if (!match.params.boardId || props.readonly || !me) return
        loadOrJoinBoard(me, teamId, match.params.boardId)
    }, [teamId, match.params.boardId, me?.id])

    // Track when board has been loaded at least once
    useEffect(() => {
        if (currentBoard) {
            setBoardWasLoaded(true)
        }
    }, [currentBoard])

    // When the board is removed from the store while viewing (e.g. user was removed via websocket),
    // re-verify access so we show access-denied instead of the template picker.
    // Skip if the board was deleted (WS deletion event already triggered navigation away).
    useEffect(() => {
        if (!match.params.boardId || props.readonly || !me || currentBoard || !boardWasLoaded) return
        if (deletedBoardIdsRef.current.has(match.params.boardId)) return
        loadOrJoinBoard(me, teamId, match.params.boardId)
    }, [teamId, match.params.boardId, me?.id, currentBoard, loadOrJoinBoard, boardWasLoaded])

    const handleUnhideBoard = async (boardID: string) => {
        if (!me || !category) {
            return
        }

        await octoClient.unhideBoard(category.id, boardID)
    }

    useEffect(() => {
        if (!teamId || !match.params.boardId) return
        if (hiddenBoardIDs.indexOf(match.params.boardId) >= 0) {
            handleUnhideBoard(match.params.boardId)
        }
    }, [me?.id, teamId, match.params.boardId])

    if (props.readonly) {
        useEffect(() => {
            if (activeBoardId && activeViewId) {
                TelemetryClient.trackEvent(TelemetryCategory, TelemetryActions.ViewSharedBoard, {board: activeBoardId, view: activeViewId})
            }
        }, [activeBoardId, activeViewId])
    }

    // Don't render board if access is denied - GlobalErrorRedirect will handle the redirect
    if (globalError === ErrorId.AccessDenied || globalError === ErrorId.InvalidReadOnlyBoard) {
        return <></>
    }

    return (
        <>
            {showJoinBoardDialog &&
                <ConfirmationDialog
                    dialogBox={{
                        heading: intl.formatMessage({id: 'boardPage.confirm-join-title', defaultMessage: 'Join private board'}),
                        subText: intl.formatMessage({
                            id: 'boardPage.confirm-join-text',
                            defaultMessage: 'You are about to join a private board without explicitly being added by the board admin. Are you sure you wish to join this private board?',
                        }),
                        confirmButtonText: intl.formatMessage({id: 'boardPage.confirm-join-button', defaultMessage: 'Join'}),
                        destructive: true, //board.channelId !== '',

                        onConfirm: onConfirmJoin,
                        onClose: () => {
                            setShowJoinBoardDialog(false)
                            history.goBack()
                        },
                    }}
                />}

            {!showJoinBoardDialog &&
                <div className='BoardPage'>
                    {!props.new && <TeamToBoardAndViewRedirect/>}
                    <BackwardCompatibilityQueryParamsRedirect/>
                    <SetWindowTitleAndIcon/>
                    <UndoRedoHotKeys/>
                    <WebsocketConnection/>
                    <VersionMessage/>

                    {!mobileWarningClosed &&
                        <div className='mobileWarning'>
                            <div>
                                <FormattedMessage
                                    id='Error.mobileweb'
                                    defaultMessage='Mobile web support is currently in early beta. Not all functionality may be present.'
                                />
                            </div>
                            <IconButton
                                onClick={() => {
                                    UserSettings.mobileWarningClosed = true
                                    setMobileWarningClosed(true)
                                }}
                                icon={<CloseIcon/>}
                                title='Close'
                                className='margin-right'
                            />
                        </div>}

                    {

                        // Don't display Templates page
                        // if readonly mode and no board defined.
                        (!props.readonly || activeBoardId !== undefined) &&
                        <Workspace
                            readonly={props.readonly || false}
                        />
                    }
                </div>
            }
        </>
    )
}

export default BoardPage
