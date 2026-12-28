// Copyright (c) 2020-present Mattermost, Inc. All Rights Reserved.
// See LICENSE.txt for license information.

import React, {useEffect} from 'react'
import {createIntl, createIntlCache} from 'react-intl'
import {Store, Action} from 'redux'
import {Provider as ReduxProvider} from 'react-redux'
import {History} from 'history'
import {GlobalState} from '@mattermost/types/store'
import {selectTeam} from 'mattermost-redux/actions/teams'

import appBarIcon from '../static/app-bar-icon.png'

import {setMattermostTheme} from './theme'
import FocalboardIcon from './widgets/icons/logo'
import GlobalHeader from './components/globalHeader/globalHeader'
import App from './app'
import store from './store'
import {setTeam} from './store/teams'
import {setClientConfig, getLegacyMode} from './store/clientConfig'
import {ClientConfig} from './config/clientConfig'
import {getProductName} from './hooks/useProductName'
import WithWebSockets from './components/withWebSockets'
import {setChannel} from './store/channels'
import {initialLoad} from './store/initialLoad'
import {Utils} from './utils'
import {customHistory} from './desktopHistory'
import {resolveChannelForBoards} from './resolveChannel'
import './styles/focalboard-variables.scss'
import './styles/main.scss'
import './styles/labels.scss'
import octoClient from './octoClient'
import {Board} from './blocks/board'
import {getMessages, getCurrentLanguage} from './i18n'
import {UserSettings} from './userSettings'
import {SuiteWindow} from './types/index'
import BoardsUnfurl from './components/boardsUnfurl/boardsUnfurl'
import RHSChannelBoards from './components/rhsChannelBoards'
import RHSChannelBoardsHeader from './components/rhsChannelBoardsHeader'
import BoardSelector from './components/boardSelector'
import wsClient, {
    MMWebSocketClient,
    WSClient,
    ACTION_UPDATE_BLOCK,
    ACTION_UPDATE_CLIENT_CONFIG,
    ACTION_UPDATE_SUBSCRIPTION,
    ACTION_UPDATE_CARD_LIMIT_TIMESTAMP,
    ACTION_UPDATE_CATEGORY,
    ACTION_UPDATE_BOARD_CATEGORY,
    ACTION_UPDATE_BOARD,
    ACTION_REORDER_CATEGORIES,
    ACTION_PLUGIN_STARTED,
} from './wsclient'
import manifest from './manifest'
import ErrorBoundary from './error_boundary'
// eslint-disable-next-line import/no-unresolved
import {PluginRegistry} from './types/mattermost-webapp'
import './plugin.scss'
import CloudUpgradeNudge from "./components/cloudUpgradeNudge/cloudUpgradeNudge"
import CreateBoardFromTemplate from './components/createBoardFromTemplate'

const windowAny = (window as SuiteWindow)
windowAny.baseURL = process.env.TARGET_IS_PRODUCT ? '/plugins/boards' : '/plugins/focalboard'
windowAny.frontendBaseURL = '/boards'
windowAny.isFocalboardPlugin = true

const clientConfigTimeoutMs = 5000

function getSubpath(siteURL: string): string {
    const url = new URL(siteURL)

    // remove trailing slashes
    return url.pathname.replace(/\/+$/, '')
}

type Props = {
    webSocketClient: MMWebSocketClient
}

let browserHistory: History<unknown>

const MainApp = (props: Props) => {
    useEffect(() => {
        // Note: the host webapp owns the `app__body` class on `document.body` across product navigation.
        document.body.classList.add('focalboard-body')
        const root = document.getElementById('root')
        if (root) {
            root.classList.add('focalboard-plugin-root')
        }

        return () => {
            document.body.classList.remove('focalboard-body')
            if (root) {
                root.classList.remove('focalboard-plugin-root')
            }
        }
    }, [])

    return (
        <ErrorBoundary>
            <ReduxProvider store={store}>
                <WithWebSockets manifest={manifest} webSocketClient={props.webSocketClient}>
                    <div id='focalboard-app'>
                        <App history={browserHistory} />
                    </div>
                    <div id='focalboard-root-portal' />
                </WithWebSockets>
            </ReduxProvider>
        </ErrorBoundary>
    )
}

const HeaderComponent = () => {
    return (
        <ErrorBoundary>
            <GlobalHeader history={browserHistory} />
        </ErrorBoundary>
    )
}

export default class Plugin {
    channelHeaderButtonId?: string
    rhsId?: string
    boardSelectorId?: string
    registry?: PluginRegistry

    // eslint-disable-next-line @typescript-eslint/no-unused-vars, @typescript-eslint/no-empty-function
    async initialize(registry: PluginRegistry, mmStore: Store<GlobalState, Action>): Promise<void> {
        const siteURL = mmStore.getState().entities.general.config.SiteURL
        const subpath = siteURL ? getSubpath(siteURL) : ''
        windowAny.frontendBaseURL = subpath + windowAny.frontendBaseURL
        windowAny.baseURL = subpath + windowAny.baseURL
        browserHistory = customHistory()
        const cache = createIntlCache()
        const intl = createIntl({
            // modeled after <IntlProvider> in webapp/src/app.tsx
            locale: getCurrentLanguage(),
            messages: getMessages(getCurrentLanguage())
        }, cache)


        this.registry = registry

        UserSettings.nameFormat = mmStore.getState().entities.preferences?.myPreferences['display_settings--name_format']?.value || null
        let theme = mmStore.getState().entities.preferences.myPreferences.theme
        setMattermostTheme(theme)

        const productID = process.env.TARGET_IS_PRODUCT ? 'boards' : manifest.id

        // register websocket handlers
        this.registry?.registerWebSocketEventHandler(`custom_${productID}_${ACTION_UPDATE_BOARD}`, (e: any) => wsClient.updateHandler(e.data))
        this.registry?.registerWebSocketEventHandler(`custom_${productID}_${ACTION_UPDATE_CATEGORY}`, (e: any) => wsClient.updateHandler(e.data))
        this.registry?.registerWebSocketEventHandler(`custom_${productID}_${ACTION_UPDATE_BOARD_CATEGORY}`, (e: any) => wsClient.updateHandler(e.data))
        this.registry?.registerWebSocketEventHandler(`custom_${productID}_${ACTION_UPDATE_CLIENT_CONFIG}`, (e: any) => wsClient.updateClientConfigHandler(e.data))
        this.registry?.registerWebSocketEventHandler(`custom_${productID}_${ACTION_UPDATE_CARD_LIMIT_TIMESTAMP}`, (e: any) => wsClient.updateCardLimitTimestampHandler(e.data))
        this.registry?.registerWebSocketEventHandler(`custom_${productID}_${ACTION_UPDATE_SUBSCRIPTION}`, (e: any) => wsClient.updateSubscriptionHandler(e.data))
        this.registry?.registerWebSocketEventHandler(`custom_${productID}_${ACTION_REORDER_CATEGORIES}`, (e) => wsClient.updateHandler(e.data))
        this.registry?.registerWebSocketEventHandler(`custom_${productID}_${ACTION_PLUGIN_STARTED}`, () => wsClient.pluginStartedHandler())

        this.registry?.registerWebSocketEventHandler('plugin_statuses_changed', (e: any) => wsClient.pluginStatusesChangedHandler(e.data))
        this.registry?.registerPostTypeComponent('custom_cloud_upgrade_nudge', CloudUpgradeNudge)
        this.registry?.registerWebSocketEventHandler('preferences_changed', (e: any) => {
            let preferences
            try {
                preferences = JSON.parse(e.data.preferences)
            } catch {
                preferences = []
            }
            if (preferences) {
                for (const preference of preferences) {
                    if (preference.category === 'theme' && theme !== preference.value) {
                        setMattermostTheme(JSON.parse(preference.value))
                        theme = preference.value
                    }
                    if (preference.category === 'display_settings' && preference.name === 'name_format') {
                        UserSettings.nameFormat = preference.value
                    }
                }
            }
        })

        // Register reconnection handler for graceful recovery
        if (this.registry?.registerReconnectHandler) {
            this.registry.registerReconnectHandler(() => {
                Utils.log('Boards plugin: WebSocket reconnected, refreshing data')
                store.dispatch(initialLoad())
            })
        }

        let lastViewedChannel = mmStore.getState().entities.channels.currentChannelId
        let prevTeamID: string

        const currentChannel = mmStore.getState().entities.channels.currentChannelId
        const initialChannelObj = resolveChannelForBoards(mmStore.getState(), currentChannel)
        if (initialChannelObj) {
            store.dispatch(setChannel(initialChannelObj))
        }

        mmStore.subscribe(() => {
            const currentUserId = mmStore.getState().entities.users.currentUserId
            const currentChannel = mmStore.getState().entities.channels.currentChannelId
            if (lastViewedChannel !== currentChannel && currentChannel) {
                localStorage.setItem('focalboardLastViewedChannel:' + currentUserId, currentChannel)
                lastViewedChannel = currentChannel
                octoClient.channelId = currentChannel
                const currentChannelObj = resolveChannelForBoards(mmStore.getState(), lastViewedChannel)
                if (currentChannelObj) {
                    store.dispatch(setChannel(currentChannelObj))
                }
            } else if (currentChannel) {
                // Member profiles can arrive after the channel is selected.
                // Refresh the stored name without treating this as a channel switch.
                const currentChannelObj = resolveChannelForBoards(mmStore.getState(), currentChannel)
                const storedChannel = store.getState().channels.current
                if (
                    currentChannelObj &&
                    (currentChannelObj.id !== storedChannel?.id ||
                        currentChannelObj.display_name !== storedChannel?.display_name)
                ) {
                    store.dispatch(setChannel(currentChannelObj))
                }
            }

            // Watch for change in active team.
            // This handles the user selecting a team from the team sidebar.
            const currentTeamID = mmStore.getState().entities.teams.currentTeamId
            if (currentTeamID && currentTeamID !== prevTeamID) {
                if (prevTeamID && window.location.pathname.startsWith(windowAny.frontendBaseURL || '')) {
                    // Don't re-push the URL if we're already on a URL for the current team
                    if (!window.location.pathname.startsWith(`${(windowAny.frontendBaseURL || '')}/team/${currentTeamID}`))
                        browserHistory.push(`/team/${currentTeamID}`)
                }
                prevTeamID = currentTeamID
                store.dispatch(setTeam(currentTeamID))
                octoClient.teamId = currentTeamID
                store.dispatch(initialLoad())
            }

            if (currentTeamID && currentTeamID !== prevTeamID) {
                let theme = mmStore.getState().entities.preferences.myPreferences[`theme--${currentTeamID}`]
                if (!theme) {
                    theme = mmStore.getState().entities.preferences.myPreferences['theme--'] || mmStore.getState().entities.preferences.myPreferences.theme
                }
                setMattermostTheme(theme)
            }
        })

        let fbPrevTeamID = store.getState().teams.currentId
        store.subscribe(() => {
            const currentTeamID: string = store.getState().teams.currentId
            const currentUserId = mmStore.getState().entities.users.currentUserId
            if (currentTeamID !== fbPrevTeamID) {
                fbPrevTeamID = currentTeamID
                // eslint-disable-next-line @typescript-eslint/ban-ts-comment
                // @ts-ignore
                mmStore.dispatch(selectTeam(currentTeamID))
                localStorage.setItem(`user_prev_team:${currentUserId}`, currentTeamID)
            }
        })

        let configFromWebsocket = false
        wsClient.addOnConfigChange((_: WSClient, config: ClientConfig) => {
            configFromWebsocket = true
            store.dispatch(setClientConfig(config))
        })

        const clientConfigRequest = octoClient.getClientConfig().then((clientConfig) => {
            if (clientConfig && !configFromWebsocket) {
                store.dispatch(setClientConfig(clientConfig))
            }
        }).catch((e) => {
            Utils.logError(`Boards plugin: failed to fetch client config: ${e}`)
        })
        await Promise.race([clientConfigRequest, new Promise((resolve) => setTimeout(resolve, clientConfigTimeoutMs))])
        const legacyMode = getLegacyMode(store.getState())
        const productName = getProductName(intl, legacyMode)

        if (this.registry.registerProduct) {
            windowAny.frontendBaseURL = subpath + '/boards'

            const {rhsId, toggleRHSPlugin} = this.registry.registerRightHandSidebarComponent(
                (props: {webSocketClient: MMWebSocketClient}) => (
                    <ReduxProvider store={store}>
                        <WithWebSockets manifest={manifest} webSocketClient={props.webSocketClient}>
                            <RHSChannelBoards />
                        </WithWebSockets>
                    </ReduxProvider>
                ),
                <ErrorBoundary>
                    <ReduxProvider store={store}>
                        <RHSChannelBoardsHeader />
                    </ReduxProvider>
                </ErrorBoundary>
                ,
            )
            this.rhsId = rhsId

            this.channelHeaderButtonId = registry.registerChannelHeaderButtonAction(<FocalboardIcon />, () => mmStore.dispatch(toggleRHSPlugin), productName, productName)

            this.registry.registerProduct(
                '/boards',
                'product-boards',
                productName,
                '/boards',
                MainApp,
                HeaderComponent,
                () => null,
                true,
            )

            if (this.registry.registerAppBarComponent) {
                this.registry.registerAppBarComponent(Utils.buildURL(appBarIcon, true), () => mmStore.dispatch(toggleRHSPlugin), legacyMode ? intl.formatMessage({id: 'AppBar.Tooltip.legacy', defaultMessage: 'Toggle Linked Legacy Boards'}) : intl.formatMessage({id: 'AppBar.Tooltip', defaultMessage: 'Toggle Linked Boards'}))
            }

            if (this.registry.registerActionAfterChannelCreation) {
                this.registry.registerActionAfterChannelCreation((props: {
                    setCanCreate: (canCreate: boolean) => void,
                    setAction: (fn: () => (channelId: string, teamId: string) => Promise<Board | undefined>) => void,
                    newBoardInfoIcon: React.ReactNode,
                }) => (
                    <ReduxProvider store={store}>
                        <CreateBoardFromTemplate
                            setCanCreate={props.setCanCreate}
                            setAction={props.setAction}
                            newBoardInfoIcon={props.newBoardInfoIcon}
                        />
                    </ReduxProvider>
                ))
            }

            this.registry.registerPostWillRenderEmbedComponent(
                (embed) => embed.type === 'boards',
                (props: {embed: {data: string}, webSocketClient: MMWebSocketClient}) => (
                    <ReduxProvider store={store}>
                        <BoardsUnfurl
                            embed={props.embed}
                            webSocketClient={props.webSocketClient}
                        />
                    </ReduxProvider>
                ),
                false
            )

            // Site statistics handler
            if (registry.registerSiteStatisticsHandler) {
                registry.registerSiteStatisticsHandler(async () => {
                    const siteStats = await octoClient.getSiteStatistics()
                    if (siteStats) {
                        const boardsName = getLegacyMode(store.getState()) ? intl.formatMessage({id: 'SiteStats.total_boards.legacy', defaultMessage: 'Total Legacy Boards'}) : intl.formatMessage({id: 'SiteStats.total_boards', defaultMessage: 'Total Boards'})
                        return {
                            boards_count: {
                                name: boardsName,
                                id: 'total_boards',
                                icon: 'icon-product-boards',
                                value: siteStats.board_count,
                            },
                            cards_count: {
                                name: intl.formatMessage({id: 'SiteStats.total_cards', defaultMessage: 'Total Cards'}),
                                id: 'total_cards',
                                icon: 'icon-products',
                                value: siteStats.card_count,
                            },
                        }
                    }
                    return {}
                })
            }
        }

        this.boardSelectorId = this.registry.registerRootComponent((props: {webSocketClient: MMWebSocketClient}) => (
            <ReduxProvider store={store}>
                <WithWebSockets manifest={manifest} webSocketClient={props.webSocketClient}>
                    <BoardSelector />
                </WithWebSockets>
            </ReduxProvider>
        ))

        windowAny.getCurrentTeamId = (): string => {
            // eslint-disable-next-line @typescript-eslint/ban-ts-comment
            // @ts-ignore
            return mmStore.getState().entities.teams.currentTeamId
        }
    }

    uninitialize(): void {
        if (this.channelHeaderButtonId) {
            this.registry?.unregisterComponent(this.channelHeaderButtonId)
        }
        if (this.rhsId) {
            this.registry?.unregisterComponent(this.rhsId)
        }
        if (this.boardSelectorId) {
            this.registry?.unregisterComponent(this.boardSelectorId)
        }

        // unregister websocket handlers
        this.registry?.unregisterWebSocketEventHandler(wsClient.clientPrefix + ACTION_UPDATE_BLOCK)
    }
}
