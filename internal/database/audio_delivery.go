package database

import (
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

var ErrAudioDeliveryExists = errors.New("audio delivery request already exists")

type AudioDelivery struct {
	ID                string    `bson:"_id" json:"id"`
	ChannelID         int64     `bson:"channel_id" json:"channel_id"`
	Title             string    `bson:"title" json:"title"`
	Performer         string    `bson:"performer,omitempty" json:"performer,omitempty"`
	FileName          string    `bson:"file_name" json:"file_name"`
	FileSize          int64     `bson:"file_size" json:"file_size"`
	Status            string    `bson:"status" json:"status"`
	TelegramMessageID int64     `bson:"telegram_message_id,omitempty" json:"telegram_message_id,omitempty"`
	Error             string    `bson:"error,omitempty" json:"error,omitempty"`
	CreatedAt         time.Time `bson:"created_at" json:"created_at"`
	UpdatedAt         time.Time `bson:"updated_at" json:"updated_at"`
}

func GetAudioDeliveryChannelID() (int64, error) {
	state, err := getBotState()
	if err != nil {
		return 0, err
	}
	return state.AudioDeliveryChannelID, nil
}

func SetAudioDeliveryChannelID(channelID int64) error {
	if channelID >= 0 {
		return errors.New("channel ID must be negative")
	}
	return modifyBotState(func(state *BotState) bool {
		if state.AudioDeliveryChannelID == channelID {
			return false
		}
		state.AudioDeliveryChannelID = channelID
		return true
	})
}

func CreateAudioDelivery(delivery *AudioDelivery) error {
	c, cancel := ctx()
	defer cancel()
	if _, err := audioDeliveriesColl.InsertOne(c, delivery); err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return ErrAudioDeliveryExists
		}
		return fmt.Errorf("failed to create audio delivery: %w", err)
	}
	return nil
}

func GetAudioDelivery(id string) (*AudioDelivery, error) {
	c, cancel := ctx()
	defer cancel()
	var delivery AudioDelivery
	err := audioDeliveriesColl.FindOne(c, bson.M{"_id": id}).Decode(&delivery)
	if err == mongo.ErrNoDocuments {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get audio delivery: %w", err)
	}
	return &delivery, nil
}

func UpdateAudioDelivery(delivery *AudioDelivery) error {
	c, cancel := ctx()
	defer cancel()
	result, err := audioDeliveriesColl.UpdateOne(c, bson.M{"_id": delivery.ID}, bson.M{"$set": bson.M{
		"status":              delivery.Status,
		"telegram_message_id": delivery.TelegramMessageID,
		"error":               delivery.Error,
		"updated_at":          delivery.UpdatedAt,
	}})
	if err != nil {
		return fmt.Errorf("failed to update audio delivery: %w", err)
	}
	if result.MatchedCount == 0 {
		return errors.New("audio delivery request not found")
	}
	return nil
}

func ListAudioDeliveries(limit int64) ([]AudioDelivery, error) {
	c, cancel := ctx()
	defer cancel()
	cursor, err := audioDeliveriesColl.Find(c, bson.M{},
		options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}}).SetLimit(limit))
	if err != nil {
		return nil, fmt.Errorf("failed to list audio deliveries: %w", err)
	}
	defer cursor.Close(c)
	var deliveries []AudioDelivery
	if err := cursor.All(c, &deliveries); err != nil {
		return nil, fmt.Errorf("failed to decode audio deliveries: %w", err)
	}
	return deliveries, nil
}

func AudioDeliveryCounts() (map[string]int64, error) {
	c, cancel := ctx()
	defer cancel()
	counts := make(map[string]int64, 4)
	for _, status := range []string{"queued", "sending", "sent", "delivery_uncertain"} {
		count, err := audioDeliveriesColl.CountDocuments(c, bson.M{"status": status})
		if err != nil {
			return nil, fmt.Errorf("failed to count %s audio deliveries: %w", status, err)
		}
		counts[status] = count
	}
	return counts, nil
}

func RecoverInterruptedAudioDeliveries() error {
	c, cancel := ctx()
	defer cancel()
	result, err := audioDeliveriesColl.UpdateMany(c,
		bson.M{"status": bson.M{"$in": []string{"queued", "sending"}}},
		bson.M{"$set": bson.M{
			"status":     "delivery_uncertain",
			"error":      "The bot restarted during delivery. Check the channel before submitting again.",
			"updated_at": time.Now().UTC(),
		}},
	)
	if err != nil {
		return fmt.Errorf("failed to recover interrupted audio deliveries: %w", err)
	}
	if result.ModifiedCount > 0 {
		logr.Warnf("marked %d interrupted audio delivery request(s) as uncertain", result.ModifiedCount)
	}
	return nil
}

func ensureAudioDeliveryIndexes() {
	if audioDeliveriesColl == nil {
		return
	}
	c, cancel := ctx()
	defer cancel()
	if _, err := audioDeliveriesColl.Indexes().CreateOne(c, mongo.IndexModel{
		Keys: bson.D{{Key: "created_at", Value: -1}},
	}); err != nil {
		logr.Warnf("failed to create audio delivery index: %v", err)
	}
}
