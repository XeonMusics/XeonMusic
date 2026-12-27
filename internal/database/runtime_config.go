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
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

type runtimeConfigOverride struct {
	Key       string    `bson:"_id"`
	Value     []byte    `bson:"value"`
	UpdatedAt time.Time `bson:"updated_at"`
}

func RuntimeConfigOverrides() (map[string][]byte, error) {
	c, cancel := ctx()
	defer cancel()

	cursor, err := runtimeConfigColl.Find(c, bson.M{})
	if err != nil {
		return nil, fmt.Errorf("find runtime config overrides: %w", err)
	}
	defer cursor.Close(c)

	var entries []runtimeConfigOverride
	if err := cursor.All(c, &entries); err != nil {
		return nil, fmt.Errorf("decode runtime config overrides: %w", err)
	}

	overrides := make(map[string][]byte, len(entries))
	for _, entry := range entries {
		overrides[entry.Key] = entry.Value
	}
	return overrides, nil
}

func SaveRuntimeConfigOverride(key string, value []byte) error {
	c, cancel := ctx()
	defer cancel()

	_, err := runtimeConfigColl.UpdateOne(
		c,
		bson.M{"_id": key},
		bson.M{"$set": bson.M{"value": value, "updated_at": time.Now().UTC()}},
		upsertOpt,
	)
	if err != nil {
		return fmt.Errorf("save runtime config override: %w", err)
	}
	return nil
}

func DeleteRuntimeConfigOverride(key string) error {
	c, cancel := ctx()
	defer cancel()

	_, err := runtimeConfigColl.DeleteOne(c, bson.M{"_id": key})
	if err != nil {
		return fmt.Errorf("delete runtime config override: %w", err)
	}
	return nil
}
