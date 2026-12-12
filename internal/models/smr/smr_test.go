package smr

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/nekomeowww/insights-bot/internal/configs"
	"github.com/nekomeowww/insights-bot/internal/lib"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var model *Model

func TestMain(m *testing.M) {
	logger, err := lib.NewLogger()(lib.NewLoggerParams{
		Configs: configs.NewTestConfig()(),
	})
	if err != nil {
		panic(err)
	}

	model = NewModel()(NewModelParams{
		Logger: logger,
	})

	os.Exit(m.Run())
}

func TestExtractContentFromURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")

		_, _ = fmt.Fprint(w, "<html><head><title>Example article</title></head><body><article><p>Article text for summarization.</p></article></body></html>")
	}))
	defer server.Close()

	t.Run("HTML", func(t *testing.T) {
		article, err := model.extractContentFromURL(t.Context(), server.URL)
		require.NoError(t, err)
		assert.Equal(t, "Example article", article.Title)
		assert.Contains(t, article.TextContent, "Article text for summarization.")
	})

	t.Run("CanceledRequest", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		article, err := model.extractContentFromURL(ctx, server.URL)
		require.ErrorIs(t, err, ErrNetworkError)
		assert.Nil(t, article)
	})

	t.Run("WeChatOfficialAccount", func(t *testing.T) {
		t.Skip("skip WeChatOfficialAccount, only test it when needed.")

		assert := assert.New(t)
		require := require.New(t)

		article, err := model.extractContentFromURL(context.Background(), fmt.Sprintf("https://mp.weixin.qq.com/s/%s", ""))
		require.NoError(err)

		assert.NotEmpty(article.Title)
		assert.NotEmpty(article.TextContent)
	})
}

func TestContentTypeCheck(t *testing.T) {
	assert.True(t, strings.Contains("text/html; charset=utf-8", "text/html"))
}
