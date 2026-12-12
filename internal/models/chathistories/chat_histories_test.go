package chathistories

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"github.com/samber/lo"
	goopenai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nekomeowww/insights-bot/ent"
	"github.com/nekomeowww/insights-bot/ent/chathistories"
	"github.com/nekomeowww/insights-bot/internal/configs"
	"github.com/nekomeowww/insights-bot/internal/datastore"
	"github.com/nekomeowww/insights-bot/internal/lib"
	"github.com/nekomeowww/insights-bot/internal/thirdparty/openai"
	"github.com/nekomeowww/insights-bot/internal/thirdparty/openai/openaimock"
	"github.com/nekomeowww/insights-bot/pkg/tutils"
	"github.com/nekomeowww/xo"
)

var model *Model

func TestMain(m *testing.M) {
	config := configs.NewTestConfig()()

	logger, err := lib.NewLogger()(lib.NewLoggerParams{
		Configs: config,
	})
	if err != nil {
		panic(err)
	}

	ent, err := tutils.NewTestEnt(config)
	if err != nil {
		panic(err)
	}

	redis, err := datastore.NewRedis()(datastore.NewRedisParams{
		Configs: config,
	})
	if err != nil {
		panic(err)
	}

	model, err = NewModel()(NewModelParams{
		Ent:    ent,
		Logger: logger,
		OpenAI: &openaimock.MockClient{},
		Redis:  redis,
	})
	if err != nil {
		panic(err)
	}

	os.Exit(m.Run())
}

func TestExtractTextFromMessage(t *testing.T) {
	t.Run("MixedUrlsAndTextLinks", func(t *testing.T) {
		assert := assert.New(t)
		require := require.New(t)

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/docs":
				_, _ = fmt.Fprint(w, "<title>Documentation</title>")
			case "/long":
				_, _ = fmt.Fprintf(w, "<title>%s</title>", strings.Repeat("文", 201))
			default:
				http.NotFound(w, r)
			}
		}))
		defer server.Close()

		docs, long, missing := server.URL+"/docs", server.URL+"/long", server.URL+"/missing"
		message := &tgbotapi.Message{
			Text: "看看这个 " + docs + " " + long + " " + missing,
			Entities: []tgbotapi.MessageEntity{
				{Type: "text_link", Offset: 2, Length: 2, URL: "https://example.org/%E6%96%87"},
				{Type: "url", Offset: 5, Length: len(docs)},
				{Type: "url", Offset: 6 + len(docs), Length: len(long)},
				{Type: "url", Offset: 7 + len(docs) + len(long), Length: len(missing)},
			},
		}

		openaiClient, ok := model.openAI.(*openaimock.MockClient)
		require.True(ok)

		openaiClient.SummarizeAnyStub = func(ctx context.Context, s string) (*goopenai.ChatCompletionResponse, error) {
			return &goopenai.ChatCompletionResponse{
				Choices: []goopenai.ChatCompletionChoice{{Message: goopenai.ChatCompletionMessage{Content: "摘要"}}},
			}, nil
		}

		expect := fmt.Sprintf("看看[这个](https://example.org/文) [Documentation](%s) [摘要](%s) %s", docs, long, missing)
		assert.Equal(expect, model.ExtractTextFromMessage(message))
	})
}

func TestSaveOneTelegramChatHistory(t *testing.T) {
	assert := assert.New(t)
	require := require.New(t)

	message := &tgbotapi.Message{
		MessageID: int(xo.RandomInt64()),
		From: &tgbotapi.User{
			ID:        xo.RandomInt64(),
			FirstName: xo.RandomHashString(5),
			UserName:  xo.RandomHashString(10),
		},
		Chat: &tgbotapi.Chat{
			ID: xo.RandomInt64(),
		},
		Date: int(time.Now().Unix()),
		Text: xo.RandomHashString(10),
	}
	err := model.SaveOneTelegramChatHistory(message)
	require.NoError(err)

	chatHistory, err := model.ent.ChatHistories.
		Query().
		Where(
			chathistories.ChatID(message.Chat.ID),
			chathistories.MessageID(int64(message.MessageID)),
		).
		First(context.Background())
	require.NoError(err)
	require.NotNil(chatHistory)

	assert.Equal(message.Chat.ID, chatHistory.ChatID)
	assert.Equal(int64(message.MessageID), chatHistory.MessageID)
	assert.Equal(message.From.ID, chatHistory.UserID)
	assert.Equal(message.From.FirstName, chatHistory.FullName)
	assert.Equal(message.From.UserName, chatHistory.Username)
	assert.Equal(message.Text, chatHistory.Text)
	assert.Equal(time.Unix(int64(message.Date), 0).UnixMilli(), chatHistory.ChattedAt)
}

func TestUpdateOneTelegramChatHistory(t *testing.T) {
	assert := assert.New(t)
	require := require.New(t)

	message := &tgbotapi.Message{
		MessageID: int(xo.RandomInt64()),
		From: &tgbotapi.User{
			ID:        xo.RandomInt64(),
			FirstName: xo.RandomHashString(5),
			UserName:  xo.RandomHashString(10),
		},
		Chat: &tgbotapi.Chat{
			ID: xo.RandomInt64(),
		},
		Date: int(time.Now().Unix()),
		Text: xo.RandomHashString(10),
	}
	err := model.SaveOneTelegramChatHistory(message)
	require.NoError(err)

	message.Text = xo.RandomHashString(10)
	err = model.UpdateOneTelegramChatHistory(message)
	require.NoError(err)

	chatHistory, err := model.ent.ChatHistories.
		Query().
		Where(
			chathistories.ChatID(message.Chat.ID),
			chathistories.MessageID(int64(message.MessageID)),
		).
		First(context.Background())
	require.NoError(err)
	require.NotNil(chatHistory)

	assert.Equal(message.Chat.ID, chatHistory.ChatID)
	assert.Equal(message.Text, chatHistory.Text)
}

func TestFindLastOneHourChatHistories(t *testing.T) {
	assert := assert.New(t)
	require := require.New(t)

	chatID := xo.RandomInt64()

	message1 := &tgbotapi.Message{
		MessageID: 1,
		From: &tgbotapi.User{
			ID:        xo.RandomInt64(),
			FirstName: xo.RandomHashString(5),
			UserName:  xo.RandomHashString(10),
		},
		Chat: &tgbotapi.Chat{ID: chatID},
		Date: int(time.Now().Unix()),
		Text: xo.RandomHashString(10),
	}

	message2 := &tgbotapi.Message{
		MessageID: 2,
		From: &tgbotapi.User{
			ID:        xo.RandomInt64(),
			FirstName: xo.RandomHashString(5),
			UserName:  xo.RandomHashString(10),
		},
		Chat: &tgbotapi.Chat{ID: chatID},
		Date: int(time.Now().Unix()),
		Text: xo.RandomHashString(10),
	}

	message3 := &tgbotapi.Message{
		MessageID: 3,
		From: &tgbotapi.User{
			ID:        xo.RandomInt64(),
			FirstName: xo.RandomHashString(5),
			UserName:  xo.RandomHashString(10),
		},
		Chat: &tgbotapi.Chat{ID: chatID},
		Date: int(time.Now().Unix()),
		Text: xo.RandomHashString(10),
	}

	err := model.SaveOneTelegramChatHistory(message1)
	require.NoError(err)

	err = model.SaveOneTelegramChatHistory(message2)
	require.NoError(err)

	err = model.SaveOneTelegramChatHistory(message3)
	require.NoError(err)

	histories, err := model.FindLastOneHourChatHistories(chatID)
	require.NoError(err)
	require.Len(histories, 3)

	assert.Equal([]int64{1, 2, 3}, lo.Map(histories, func(item *ent.ChatHistories, _ int) int64 {
		return item.MessageID
	}))
}

func TestEncodeMessageIDIntoVirtualMessageID(t *testing.T) {
	messageID1 := xo.RandomInt64()
	messageID2 := xo.RandomInt64()
	messageID3 := xo.RandomInt64()
	replyToMessageID1 := xo.RandomInt64()

	mVirtualIDs := model.encodeMessageIDIntoVirtualMessageID([]*ent.ChatHistories{
		{MessageID: messageID1, RepliedToMessageID: replyToMessageID1},
		{MessageID: messageID2},
		{MessageID: messageID3},
	})

	assert.Equal(t, map[int64]int64{
		1: messageID1,
		2: replyToMessageID1,
		3: messageID2,
		4: messageID3,
	}, mVirtualIDs)
}

func TestDecodeMessageIDFromVirtualMessageID(t *testing.T) {
	messageID1 := xo.RandomInt64()
	messageID2 := xo.RandomInt64()
	messageID3 := xo.RandomInt64()
	replyToMessageID1 := xo.RandomInt64()

	mVirtualIDs := map[int64]int64{
		1: messageID1,
		2: replyToMessageID1,
		3: messageID2,
		4: messageID3,
	}

	outputs := []*openai.ChatHistorySummarizationOutputs{
		{SinceID: 1, Discussion: []*openai.ChatHistorySummarizationOutputsDiscussion{
			{KeyIDs: []int64{1, 2}},
		}},
		{SinceID: 3, Discussion: []*openai.ChatHistorySummarizationOutputsDiscussion{
			{KeyIDs: []int64{3}},
		}},
		{SinceID: 4, Discussion: []*openai.ChatHistorySummarizationOutputsDiscussion{
			{KeyIDs: []int64{4}},
		}},
	}

	model.decodeMessageIDFromVirtualMessageID(mVirtualIDs, outputs)

	assert.Equal(t, []*openai.ChatHistorySummarizationOutputs{
		{SinceID: messageID1, Discussion: []*openai.ChatHistorySummarizationOutputsDiscussion{
			{KeyIDs: []int64{messageID1, replyToMessageID1}},
		}},
		{SinceID: messageID2, Discussion: []*openai.ChatHistorySummarizationOutputsDiscussion{
			{KeyIDs: []int64{messageID2}},
		}},
		{SinceID: messageID3, Discussion: []*openai.ChatHistorySummarizationOutputsDiscussion{
			{KeyIDs: []int64{messageID3}},
		}},
	}, outputs)
}
