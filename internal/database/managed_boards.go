/*
 * ● 乂𝛆𝛐𝛈𝐌𝛖𝚜𝛊𝛓
 * ○ A high-performance engine for streaming music in Telegram voicechats.
 *
 * Copyright (C) 2026 TheTeamVivek
 *
 * This program is free software: you can redistribute it and/or modify it under the
 * terms of the GNU General Public License as published by the Free Software Foundation,
 * either version 3 of the License, or (at your option) any later version.
 *
 * This program is distributed in the hope that it will be useful, but WITHOUT ANY
 * WARRANTY; without even the implied warranty of MERCHANTABILITY or FITNESS FOR A
 * PARTICULAR PURPOSE. See the GNU General Public License for more details.
 *
 */

package database

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

var (
	ErrManagedBoardNotFound     = errors.New("managed bot board not found")
	ErrManagedGroupNotFound     = errors.New("managed bot group not found")
	ErrManagedBroadcastNotFound = errors.New("managed bot broadcast not found")
)

type ManagedBoard struct {
	ID                string    `bson:"_id"`
	OwnerID           int64     `bson:"owner_id"`
	Name              string    `bson:"name"`
	BotID             int64     `bson:"bot_id"`
	BotUsername       string    `bson:"bot_username"`
	EncryptedBotToken []byte    `bson:"encrypted_bot_token"`
	EncryptedCookies  []byte    `bson:"encrypted_cookies,omitempty"`
	CreatedAt         time.Time `bson:"created_at"`
	UpdatedAt         time.Time `bson:"updated_at"`
}

type ManagedGroup struct {
	ID        string    `bson:"_id"`
	BoardID   string    `bson:"board_id"`
	OwnerID   int64     `bson:"owner_id"`
	ChatID    int64     `bson:"chat_id"`
	Title     string    `bson:"title"`
	Username  string    `bson:"username,omitempty"`
	Type      string    `bson:"type"`
	Label     string    `bson:"label,omitempty"`
	Category  string    `bson:"category,omitempty"`
	Enabled   bool      `bson:"enabled"`
	Position  int       `bson:"position"`
	AddedAt   time.Time `bson:"added_at"`
	UpdatedAt time.Time `bson:"updated_at"`
}

type ManagedBroadcastFailure struct {
	ChatID  int64  `bson:"chat_id"`
	Message string `bson:"message"`
}

type ManagedBroadcast struct {
	ID        string                    `bson:"_id"`
	BoardID   string                    `bson:"board_id"`
	OwnerID   int64                     `bson:"owner_id"`
	Text      string                    `bson:"text"`
	TargetIDs []int64                   `bson:"target_ids"`
	Status    string                    `bson:"status"`
	Completed int                       `bson:"completed"`
	Succeeded int                       `bson:"succeeded"`
	Failures  []ManagedBroadcastFailure `bson:"failures"`
	CreatedAt time.Time                 `bson:"created_at"`
	UpdatedAt time.Time                 `bson:"updated_at"`
	EndedAt   time.Time                 `bson:"ended_at,omitempty"`
}

func ensureManagedBoardIndexes() {
	if managedBoardsColl == nil {
		return
	}
	c, cancel := ctx()
	defer cancel()

	for _, index := range []mongo.IndexModel{
		{Keys: bson.D{{Key: "owner_id", Value: 1}, {Key: "created_at", Value: -1}}},
		{
			Keys:    bson.D{{Key: "owner_id", Value: 1}, {Key: "bot_id", Value: 1}},
			Options: options.Index().SetUnique(true),
		},
	} {
		if _, err := managedBoardsColl.Indexes().CreateOne(c, index); err != nil {
			logr.Warnf("failed to create managed board index: %v", err)
		}
	}
	if _, err := managedGroupsColl.Indexes().CreateOne(c, mongo.IndexModel{
		Keys:    bson.D{{Key: "board_id", Value: 1}, {Key: "chat_id", Value: 1}},
		Options: options.Index().SetUnique(true),
	}); err != nil {
		logr.Warnf("failed to create managed group index: %v", err)
	}
	if _, err := boardBroadcastsColl.Indexes().CreateOne(c, mongo.IndexModel{
		Keys: bson.D{{Key: "board_id", Value: 1}, {Key: "created_at", Value: -1}},
	}); err != nil {
		logr.Warnf("failed to create managed broadcast index: %v", err)
	}
}

func CreateManagedBoard(board *ManagedBoard) error {
	c, cancel := ctx()
	defer cancel()
	if _, err := managedBoardsColl.InsertOne(c, board); err != nil {
		return fmt.Errorf("failed to create managed bot board: %w", err)
	}
	return nil
}

func ListManagedBoards(ownerID int64) ([]ManagedBoard, error) {
	c, cancel := ctx()
	defer cancel()

	cursor, err := managedBoardsColl.Find(
		c,
		bson.M{"owner_id": ownerID},
		options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}}),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to list managed bot boards: %w", err)
	}
	defer cursor.Close(c)

	var boards []ManagedBoard
	if err := cursor.All(c, &boards); err != nil {
		return nil, fmt.Errorf("failed to decode managed bot boards: %w", err)
	}
	return boards, nil
}

func GetManagedBoard(ownerID int64, boardID string) (*ManagedBoard, error) {
	c, cancel := ctx()
	defer cancel()

	var board ManagedBoard
	err := managedBoardsColl.FindOne(c, bson.M{"_id": boardID, "owner_id": ownerID}).Decode(&board)
	if err == mongo.ErrNoDocuments {
		return nil, ErrManagedBoardNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get managed bot board: %w", err)
	}
	return &board, nil
}

func RenameManagedBoard(ownerID int64, boardID, name string) error {
	c, cancel := ctx()
	defer cancel()
	result, err := managedBoardsColl.UpdateOne(c,
		bson.M{"_id": boardID, "owner_id": ownerID},
		bson.M{"$set": bson.M{"name": name, "updated_at": time.Now()}},
	)
	if err != nil {
		return fmt.Errorf("failed to rename managed bot board: %w", err)
	}
	if result.MatchedCount == 0 {
		return ErrManagedBoardNotFound
	}
	return nil
}

func UpdateManagedBoardToken(ownerID int64, boardID string, botID int64, username string, encryptedToken []byte) error {
	c, cancel := ctx()
	defer cancel()
	result, err := managedBoardsColl.UpdateOne(c,
		bson.M{"_id": boardID, "owner_id": ownerID},
		bson.M{"$set": bson.M{
			"bot_id":              botID,
			"bot_username":        username,
			"encrypted_bot_token": encryptedToken,
			"updated_at":          time.Now(),
		}},
	)
	if err != nil {
		return fmt.Errorf("failed to update managed bot token: %w", err)
	}
	if result.MatchedCount == 0 {
		return ErrManagedBoardNotFound
	}
	return nil
}

func SaveManagedBoardCookies(ownerID int64, boardID string, encryptedCookies []byte) error {
	c, cancel := ctx()
	defer cancel()
	result, err := managedBoardsColl.UpdateOne(c,
		bson.M{"_id": boardID, "owner_id": ownerID},
		bson.M{"$set": bson.M{"encrypted_cookies": encryptedCookies, "updated_at": time.Now()}},
	)
	if err != nil {
		return fmt.Errorf("failed to save managed bot cookies: %w", err)
	}
	if result.MatchedCount == 0 {
		return ErrManagedBoardNotFound
	}
	return nil
}

func DeleteManagedBoard(ownerID int64, boardID string) error {
	c, cancel := ctx()
	defer cancel()

	filter := bson.M{"board_id": boardID, "owner_id": ownerID}
	if _, err := managedGroupsColl.DeleteMany(c, filter); err != nil {
		return fmt.Errorf("failed to delete board groups: %w", err)
	}
	if _, err := boardBroadcastsColl.DeleteMany(c, filter); err != nil {
		return fmt.Errorf("failed to delete board broadcasts: %w", err)
	}
	result, err := managedBoardsColl.DeleteOne(c, bson.M{"_id": boardID, "owner_id": ownerID})
	if err != nil {
		return fmt.Errorf("failed to delete managed bot board: %w", err)
	}
	if result.DeletedCount == 0 {
		return ErrManagedBoardNotFound
	}
	return nil
}

func AddManagedGroup(group *ManagedGroup) error {
	c, cancel := ctx()
	defer cancel()
	group.ID = group.BoardID + ":" + strconv.FormatInt(group.ChatID, 10)
	if _, err := managedGroupsColl.InsertOne(c, group); err != nil {
		return fmt.Errorf("failed to add managed group: %w", err)
	}
	return nil
}

func ListManagedGroups(ownerID int64, boardID string) ([]ManagedGroup, error) {
	c, cancel := ctx()
	defer cancel()

	cursor, err := managedGroupsColl.Find(c,
		bson.M{"board_id": boardID, "owner_id": ownerID},
		options.Find().SetSort(bson.D{{Key: "position", Value: 1}, {Key: "title", Value: 1}}),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to list managed groups: %w", err)
	}
	defer cursor.Close(c)

	var groups []ManagedGroup
	if err := cursor.All(c, &groups); err != nil {
		return nil, fmt.Errorf("failed to decode managed groups: %w", err)
	}
	return groups, nil
}

func GetManagedGroup(ownerID int64, boardID string, chatID int64) (*ManagedGroup, error) {
	c, cancel := ctx()
	defer cancel()

	var group ManagedGroup
	err := managedGroupsColl.FindOne(c, managedGroupFilter(ownerID, boardID, chatID)).Decode(&group)
	if err == mongo.ErrNoDocuments {
		return nil, ErrManagedGroupNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get managed group: %w", err)
	}
	return &group, nil
}

func UpdateManagedGroup(group *ManagedGroup) error {
	c, cancel := ctx()
	defer cancel()

	result, err := managedGroupsColl.UpdateOne(c,
		managedGroupFilter(group.OwnerID, group.BoardID, group.ChatID),
		bson.M{"$set": bson.M{
			"title":      group.Title,
			"username":   group.Username,
			"type":       group.Type,
			"label":      group.Label,
			"category":   group.Category,
			"enabled":    group.Enabled,
			"position":   group.Position,
			"updated_at": time.Now(),
		}},
	)
	if err != nil {
		return fmt.Errorf("failed to update managed group: %w", err)
	}
	if result.MatchedCount == 0 {
		return ErrManagedGroupNotFound
	}
	return nil
}

func DeleteManagedGroup(ownerID int64, boardID string, chatID int64) error {
	c, cancel := ctx()
	defer cancel()
	result, err := managedGroupsColl.DeleteOne(c, managedGroupFilter(ownerID, boardID, chatID))
	if err != nil {
		return fmt.Errorf("failed to delete managed group: %w", err)
	}
	if result.DeletedCount == 0 {
		return ErrManagedGroupNotFound
	}
	return nil
}

func managedGroupFilter(ownerID int64, boardID string, chatID int64) bson.M {
	return bson.M{
		"_id":      boardID + ":" + strconv.FormatInt(chatID, 10),
		"board_id": boardID,
		"owner_id": ownerID,
		"chat_id":  chatID,
	}
}

func CreateManagedBroadcast(broadcast *ManagedBroadcast) error {
	c, cancel := ctx()
	defer cancel()
	if _, err := boardBroadcastsColl.InsertOne(c, broadcast); err != nil {
		return fmt.Errorf("failed to create managed broadcast: %w", err)
	}
	return nil
}

func UpdateManagedBroadcast(broadcast *ManagedBroadcast) error {
	c, cancel := ctx()
	defer cancel()
	result, err := boardBroadcastsColl.UpdateOne(c,
		bson.M{"_id": broadcast.ID, "board_id": broadcast.BoardID, "owner_id": broadcast.OwnerID},
		bson.M{"$set": bson.M{
			"status":     broadcast.Status,
			"completed":  broadcast.Completed,
			"succeeded":  broadcast.Succeeded,
			"failures":   broadcast.Failures,
			"updated_at": broadcast.UpdatedAt,
			"ended_at":   broadcast.EndedAt,
		}},
	)
	if err != nil {
		return fmt.Errorf("failed to update managed broadcast: %w", err)
	}
	if result.MatchedCount == 0 {
		return ErrManagedBroadcastNotFound
	}
	return nil
}

func ListManagedBroadcasts(ownerID int64, boardID string, limit int64) ([]ManagedBroadcast, error) {
	c, cancel := ctx()
	defer cancel()

	cursor, err := boardBroadcastsColl.Find(c,
		bson.M{"board_id": boardID, "owner_id": ownerID},
		options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}}).SetLimit(limit),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to list managed broadcasts: %w", err)
	}
	defer cursor.Close(c)

	var broadcasts []ManagedBroadcast
	if err := cursor.All(c, &broadcasts); err != nil {
		return nil, fmt.Errorf("failed to decode managed broadcasts: %w", err)
	}
	return broadcasts, nil
}

func GetManagedBroadcast(ownerID int64, boardID, broadcastID string) (*ManagedBroadcast, error) {
	c, cancel := ctx()
	defer cancel()

	var broadcast ManagedBroadcast
	err := boardBroadcastsColl.FindOne(c, bson.M{
		"_id":      broadcastID,
		"board_id": boardID,
		"owner_id": ownerID,
	}).Decode(&broadcast)
	if err == mongo.ErrNoDocuments {
		return nil, ErrManagedBroadcastNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get managed broadcast: %w", err)
	}
	return &broadcast, nil
}

func MarkManagedBroadcastsInterrupted() error {
	c, cancel := ctx()
	defer cancel()
	_, err := boardBroadcastsColl.UpdateMany(c, bson.M{"status": "running"},
		bson.M{"$set": bson.M{"status": "interrupted", "updated_at": time.Now(), "ended_at": time.Now()}})
	if err != nil {
		return fmt.Errorf("failed to mark managed broadcasts interrupted: %w", err)
	}
	return nil
}
