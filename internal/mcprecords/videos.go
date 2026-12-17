package mcprecords

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"agent-core/internal/mcp"

	"github.com/google/uuid"
)

var youtubeID = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

func (s store) searchYouTubeTool() mcp.Tool {
	return mcp.Tool{
		Name: "find_youtube_videos", Description: "Search YouTube for a course topic you specify. This action never saves videos.",
		InputSchema: objectSchema(map[string]any{
			"query": map[string]any{"type": "string", "minLength": 1, "maxLength": 200},
		}, "query"),
		ReadOnly: true,
		Call: func(ctx context.Context, learner mcp.Learner, raw json.RawMessage) (any, error) {
			var in struct {
				Query string `json:"query"`
			}
			if err := arguments(raw, &in); err != nil {
				return nil, err
			}
			in.Query = strings.TrimSpace(in.Query)
			if in.Query == "" || utf8.RuneCountInString(in.Query) > 200 {
				return nil, errors.New("Enter a YouTube search of 1–200 characters.")
			}
			result, _, err := s.request(ctx, learner, http.MethodGet,
				s.agentCore.JoinPath("videos", "youtube", "search"), url.Values{"q": {in.Query}}, "", nil)
			if err != nil {
				return nil, errors.New("YouTube search couldn’t finish. Try again.")
			}
			return result, nil
		},
	}
}

func (s store) saveVideoTool() mcp.Tool {
	return mcp.Tool{
		Name:        "save_course_video",
		Description: "Add a YouTube video to an existing course after the learner approves the specific course and video. Repeating the same save returns the existing video.",
		InputSchema: objectSchema(map[string]any{
			"course_id":   map[string]any{"type": "string", "format": "uuid"},
			"video_id":    map[string]any{"type": "string", "pattern": youtubeID.String()},
			"title":       map[string]any{"type": "string", "minLength": 1, "maxLength": 200},
			"description": map[string]any{"type": "string", "maxLength": 2500},
			"channel":     map[string]any{"type": "string", "maxLength": 200},
		}, "course_id", "video_id", "title"),
		Call: func(ctx context.Context, learner mcp.Learner, raw json.RawMessage) (any, error) {
			var in struct {
				CourseID    string `json:"course_id"`
				VideoID     string `json:"video_id"`
				Title       string `json:"title"`
				Description string `json:"description"`
				Channel     string `json:"channel"`
			}
			if err := arguments(raw, &in); err != nil {
				return nil, err
			}
			in.Title = strings.TrimSpace(in.Title)
			if !validID(in.CourseID) || !youtubeID.MatchString(in.VideoID) || in.Title == "" ||
				utf8.RuneCountInString(in.Title) > 200 || utf8.RuneCountInString(in.Description) > 2500 ||
				utf8.RuneCountInString(in.Channel) > 200 {
				return nil, errors.New("Provide a valid course ID, YouTube video ID, and title.")
			}
			if err := s.requireOwned(ctx, learner, courses, "owner_id", in.CourseID); err != nil {
				return nil, err
			}

			// Use the same deterministic primary key as the course video control.
			in.CourseID = strings.ToLower(in.CourseID)
			row := map[string]any{
				"id":    courseVideoID(learner.ID, in.CourseID, in.VideoID),
				"title": in.Title, "description": in.Description, "channel_name": in.Channel,
				"user_id": learner.ID, "course_id": in.CourseID, "video_id": in.VideoID,
				"video_url":     "https://www.youtube.com/watch?v=" + in.VideoID,
				"thumbnail_url": "https://i.ytimg.com/vi/" + in.VideoID + "/mqdefault.jpg",
			}
			scope := url.Values{
				"user_id": {"eq." + learner.ID}, "course_id": {"eq." + in.CourseID},
				"video_id": {"eq." + in.VideoID}, "limit": {"1"},
			}
			saved, err := s.rows(ctx, learner, videos, scope)
			if err != nil {
				return nil, err
			}
			if len(saved) > 0 {
				return saved[0], nil
			}
			_, _, writeErr := s.request(ctx, learner, http.MethodPost, s.supabase.JoinPath("rest", "v1", videos),
				url.Values{"on_conflict": {"id"}}, "resolution=ignore-duplicates,return=representation", row)
			// A concurrent save or lost response can still leave a valid row.
			saved, err = s.rows(ctx, learner, videos, scope)
			if err == nil && len(saved) > 0 {
				return saved[0], nil
			}
			if writeErr != nil {
				return nil, errors.New("This video couldn’t be added. You can retry safely.")
			}
			return nil, errors.New("Couldn’t confirm the video was added. You can retry safely.")
		},
	}
}

func courseVideoID(userID, courseID, videoID string) string {
	// All three values consist of URL-safe ASCII, so Go and JSON.stringify
	// produce identical bytes for the array.
	key, _ := json.Marshal([]string{"course-video", userID, courseID, videoID})
	sum := sha256.Sum256(key)
	sum[6] = (sum[6] & 0x0f) | 0x80
	sum[8] = (sum[8] & 0x3f) | 0x80
	id, _ := uuid.FromBytes(sum[:16])
	return id.String()
}
