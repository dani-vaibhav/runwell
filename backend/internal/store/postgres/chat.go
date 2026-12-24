package postgres

import (
	"context"
	"encoding/json"

	"github.com/dani-vaibhav/runwell/internal/store"
)

func (s *Store) CreateConversation(ctx context.Context, conversation store.Conversation) (store.Conversation, error) {
	if conversation.Title == "" {
		conversation.Title = "New conversation"
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO conversations (user_id, collection_id, title)
		VALUES ($1, $2, $3) RETURNING id`, conversation.UserID, conversation.CollectionID, conversation.Title).
		Scan(&conversation.ID)
	return conversation, err
}

func (s *Store) GetConversation(ctx context.Context, id string) (store.Conversation, error) {
	var conversation store.Conversation
	err := s.pool.QueryRow(ctx, `
		SELECT id, user_id, collection_id, title FROM conversations WHERE id = $1`, id).
		Scan(&conversation.ID, &conversation.UserID, &conversation.CollectionID, &conversation.Title)
	return conversation, mapErr(err)
}

func (s *Store) ListConversations(ctx context.Context, userID, collectionID string) ([]store.Conversation, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, user_id, collection_id, title FROM conversations
		WHERE user_id = $1 AND collection_id = $2 ORDER BY created_at DESC`, userID, collectionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	conversations := make([]store.Conversation, 0)
	for rows.Next() {
		var conversation store.Conversation
		if err := rows.Scan(&conversation.ID, &conversation.UserID, &conversation.CollectionID, &conversation.Title); err != nil {
			return nil, err
		}
		conversations = append(conversations, conversation)
	}
	return conversations, rows.Err()
}

func (s *Store) AppendMessage(ctx context.Context, message store.Message) (store.Message, error) {
	err := s.pool.QueryRow(ctx, `
		INSERT INTO messages (conversation_id, role, content) VALUES ($1, $2, $3) RETURNING id`,
		message.ConversationID, message.Role, message.Content).Scan(&message.ID)
	return message, err
}

func (s *Store) ListMessages(ctx context.Context, conversationID string) ([]store.Message, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, conversation_id, role, content FROM messages WHERE conversation_id = $1 ORDER BY created_at`, conversationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	messages := make([]store.Message, 0)
	for rows.Next() {
		var message store.Message
		if err := rows.Scan(&message.ID, &message.ConversationID, &message.Role, &message.Content); err != nil {
			return nil, err
		}
		citations, err := s.listCitations(ctx, message.ID)
		if err != nil {
			return nil, err
		}
		message.Citations = citations
		messages = append(messages, message)
	}
	return messages, rows.Err()
}

func (s *Store) SaveCitations(ctx context.Context, messageID string, citations []store.Citation) error {
	for _, citation := range citations {
		if _, err := s.pool.Exec(ctx, `
			INSERT INTO citations (message_id, chunk_id, score) VALUES ($1, $2, $3)
			ON CONFLICT (message_id, chunk_id) DO UPDATE SET score = EXCLUDED.score`,
			messageID, citation.ChunkID, citation.Score); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) SaveEvalRun(ctx context.Context, run store.EvalRun) (store.EvalRun, error) {
	if run.Metrics == nil {
		run.Metrics = map[string]float64{}
	}
	raw, err := json.Marshal(run.Metrics)
	if err != nil {
		return store.EvalRun{}, err
	}
	err = s.pool.QueryRow(ctx, `INSERT INTO eval_runs (status, metrics) VALUES ($1, $2) RETURNING id`, run.Status, raw).Scan(&run.ID)
	return run, err
}

func (s *Store) listCitations(ctx context.Context, messageID string) ([]store.Citation, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT c.chunk_id, ch.document_version_id, d.id, d.filename, ch.content, c.score
		FROM citations c
		JOIN chunks ch ON ch.id = c.chunk_id
		JOIN document_versions v ON v.id = ch.document_version_id
		JOIN documents d ON d.id = v.document_id
		WHERE c.message_id = $1`, messageID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	citations := make([]store.Citation, 0)
	for rows.Next() {
		var citation store.Citation
		if err := rows.Scan(&citation.ChunkID, &citation.VersionID, &citation.DocumentID, &citation.Filename, &citation.Content, &citation.Score); err != nil {
			return nil, err
		}
		citations = append(citations, citation)
	}
	return citations, rows.Err()
}
