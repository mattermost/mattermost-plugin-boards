// Copyright (c) 2020-present Mattermost, Inc. All Rights Reserved.
// See LICENSE.txt for license information.

import {ACTION_SUBSCRIBE_TEAM, MMWebSocketClient, WSClient} from './wsclient'

describe('WSClient pluginStartedHandler', () => {
    const subscribeAction = `custom_focalboard_${ACTION_SUBSCRIBE_TEAM}`
    const sendMessage = jest.fn()
    const onReconnect = jest.fn()
    let client: WSClient

    beforeEach(() => {
        jest.useFakeTimers()
        jest.clearAllMocks()

        client = new WSClient()
        client.initPlugin('focalboard', '1.0.0', {
            conn: {readyState: WebSocket.OPEN},
            sendMessage,
            addFirstConnectListener: jest.fn(),
            addReconnectListener: jest.fn(),
            addErrorListener: jest.fn(),
            addCloseListener: jest.fn(),
        } as unknown as MMWebSocketClient)
        client.open()
        client.subscribeToTeam('team-id')
        client.addOnReconnect(onReconnect)
        sendMessage.mockClear()
    })

    afterEach(() => {
        jest.useRealTimers()
    })

    test('resubscribes and reloads after a delay', () => {
        client.pluginStartedHandler()

        jest.advanceTimersByTime(999)
        expect(sendMessage).not.toHaveBeenCalled()

        jest.advanceTimersByTime(4001)
        expect(sendMessage).toHaveBeenCalledTimes(1)
        expect(sendMessage).toHaveBeenCalledWith(subscribeAction, {teamId: 'team-id'})
        expect(onReconnect).toHaveBeenCalledTimes(1)
    })

    test('resubscribes once when several nodes start together', () => {
        client.pluginStartedHandler()
        client.pluginStartedHandler()
        client.pluginStartedHandler()

        jest.advanceTimersByTime(5000)
        expect(sendMessage).toHaveBeenCalledTimes(1)
        expect(onReconnect).toHaveBeenCalledTimes(1)
    })
})
