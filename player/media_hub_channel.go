package main

import (
	"context"
	"strings"
)

// mediaHubOpenChannel fetches a channel's uploads and shows them as the
// Results list, so tapping a channel card opens that channel's videos.
func mediaHubOpenChannel(config *Config, channelID string) {
	channelID = strings.TrimSpace(channelID)
	if channelID == "" || config == nil {
		return
	}
	if !IsOnline() {
		ShowToast(offlinePlainNotice, ToastKindWarning)
		return
	}
	PlayActivateSound()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), ytTubeTimeout)
		defer cancel()
		name, videos, err := ytFetchChannelVideos(ctx, channelID)
		tbxPost(func() {
			if err != nil || len(videos) == 0 {
				ShowToast("Could not open this channel", ToastKindWarning)
				return
			}
			if strings.TrimSpace(name) == "" {
				name = channelID
			}
			if config.Variables.Custom == nil {
				config.Variables.Custom = map[string]interface{}{}
			}
			config.Variables.Custom[mediaResultsVar] = videos
			mediaHub.query = strings.TrimSpace(name)
			mediaHub.hasSearch = true
			mediaHub.localSearch = false
			mediaHub.searchPending = false
			mediaHub.builtAt = 0
			mediaHubSelectTab(config, mediaTabSearch, false)
			mediaHub.zone = mediaZoneContent
		})
	}()
}
