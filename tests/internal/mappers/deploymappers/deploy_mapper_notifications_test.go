package deploymappers_test

import (
	"strings"
	"testing"
	"time"

	deploymappers "harness_cli/internal/mappers/deploymappers"

	"harness_cli/internal/models/monitormodels"
)

// postRunMapperNotification is a notification with the given message and channel.
func postRunMapperNotification(channel string, message string) monitormodels.Notification {
	return monitormodels.Notification{
		SchemaVersion: monitormodels.CurrentNotificationSchemaVersion,
		Key:           "auth_error:run-a-01",
		Event:         monitormodels.NotificationEventAuthError,
		Channel:       channel,
		Delivery:      monitormodels.NotificationDeliveryLocalFile,
		RunID:         "run-a-01",
		SpecHash:      "9f2c41aa07be5d3e1c0b8a7f6e5d4c3b2a1908f7e6d5c4b3a29180f7e6d5c4b3",
		At:            time.Date(2026, 12, 9, 3, 5, 0, 0, time.UTC),
		Message:       message,
	}
}

// T23 (R28, E38; finder E-A63, E-A64): fields are mapped in order, `at` is RFC 3339 UTC, run_id is left out when
// blank, control characters in message and channel become spaces, and nil gives an empty slice.
func TestToNotificationDTOsMapsFieldsAndCleansText(t *testing.T) {
	t.Run("fields and order", func(t *testing.T) {
		first := postRunMapperNotification("email", "first message")
		second := postRunMapperNotification("email", "second message")
		second.Key = "auth_error:run-b-02"
		second.At = time.Date(2026, 12, 9, 4, 5, 0, 0, time.FixedZone("UTC+2", 2*60*60))

		notificationDTOs := deploymappers.ToNotificationDTOs([]monitormodels.Notification{first, second})

		if len(notificationDTOs) != 2 {
			t.Fatalf("expected 2 DTOs, got %d", len(notificationDTOs))
		}
		firstDTO := notificationDTOs[0]
		if firstDTO.Key != "auth_error:run-a-01" || firstDTO.Event != "auth_error" || firstDTO.Channel != "email" ||
			firstDTO.Delivery != "local_file" || firstDTO.RunID != "run-a-01" || firstDTO.Message != "first message" {
			t.Errorf("unexpected first DTO %+v", firstDTO)
		}
		if firstDTO.At != "2026-12-09T03:05:00Z" {
			t.Errorf("expected RFC 3339 UTC, got %q", firstDTO.At)
		}
		if notificationDTOs[1].Message != "second message" || notificationDTOs[1].At != "2026-12-09T02:05:00Z" {
			t.Errorf("expected order kept and the zone converted to UTC, got %+v", notificationDTOs[1])
		}
	})

	t.Run("run_id is omitted from JSON when blank", func(t *testing.T) {
		withRunID := postRunMapperNotification("email", "m")
		withoutRunID := postRunMapperNotification("email", "m")
		withoutRunID.RunID = ""

		notificationDTOs := deploymappers.ToNotificationDTOs([]monitormodels.Notification{withRunID, withoutRunID})

		firstKeys := deployMapperJSONKeys(t, notificationDTOs[0])
		secondKeys := deployMapperJSONKeys(t, notificationDTOs[1])
		if _, found := firstKeys["run_id"]; !found {
			t.Errorf("expected run_id when set")
		}
		if _, found := secondKeys["run_id"]; found {
			t.Errorf("expected no run_id when blank")
		}
		for _, key := range []string{"key", "event", "channel", "delivery", "at", "message"} {
			if _, found := secondKeys[key]; !found {
				t.Errorf("expected the key %q in the JSON", key)
			}
		}
	})

	cleanedTexts := map[string]string{
		"newline":         "line one\nline two",
		"carriage return": "line one\rline two",
		"tab":             "line one\tline two",
		"escape":          "line one\x1b[31mline two",
		"delete":          "line one\x7fline two",
		"nul":             "line one\x00line two",
	}
	for name, dirtyText := range cleanedTexts {
		t.Run("control character: "+name, func(t *testing.T) {
			notificationDTOs := deploymappers.ToNotificationDTOs([]monitormodels.Notification{postRunMapperNotification(dirtyText, dirtyText)})

			for _, shownText := range []string{notificationDTOs[0].Message, notificationDTOs[0].Channel} {
				if strings.ContainsAny(shownText, "\n\r\t\x1b\x7f\x00") {
					t.Errorf("expected no control characters, got %q", shownText)
				}
				if !strings.HasPrefix(shownText, "line one") || !strings.HasSuffix(shownText, "line two") {
					t.Errorf("expected the words to stay, got %q", shownText)
				}
			}
			if !strings.Contains(notificationDTOs[0].Message, "line one ") && name != "escape" {
				t.Errorf("expected a space where the control character was, got %q", notificationDTOs[0].Message)
			}
		})
	}

	t.Run("nil gives an empty slice, not nil", func(t *testing.T) {
		notificationDTOs := deploymappers.ToNotificationDTOs(nil)

		if notificationDTOs == nil || len(notificationDTOs) != 0 {
			t.Errorf("expected an empty non-nil slice, got %#v", notificationDTOs)
		}
	})
}
