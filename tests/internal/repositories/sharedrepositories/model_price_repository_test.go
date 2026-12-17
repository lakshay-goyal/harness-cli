package sharedrepositories_test

import (
	"errors"
	"io/fs"
	"testing"
	"time"

	sharedrepositories "harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// modelPriceWriteFailingStore is a memory store whose WriteFile always fails.
type modelPriceWriteFailingStore struct{ *storage.MemoryFileStore }

func (modelPriceWriteFailingStore) WriteFile(string, []byte) error { return testutil.ErrDiskFull }

// T5: the price list is saved as cache/model_prices.json with its date and read back unchanged.
func TestModelPriceRepositorySavesAndFindsTheList(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	repository := sharedrepositories.NewModelPriceRepository(fileStore)
	savedList := types.ModelPriceList{
		FetchedAt: time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC),
		Models:    []types.ModelListPrice{{Model: "qwen/qwen4-35b-a3b", InputPerMillionUSD: 0.1, OutputPerMillionUSD: 0.4, CacheReadPerMillionUSD: 0.01, Source: "openrouter_list_price"}},
	}

	saveError := repository.SaveModelPrices(savedList)
	foundList, findError := repository.FindModelPrices()

	if saveError != nil || findError != nil {
		t.Fatalf("expected no errors, got %v and %v", saveError, findError)
	}
	if _, err := fileStore.ReadFile("cache/model_prices.json"); err != nil {
		t.Errorf("expected cache/model_prices.json, got %v", err)
	}
	if !foundList.FetchedAt.Equal(savedList.FetchedAt) || len(foundList.Models) != 1 || foundList.Models[0] != savedList.Models[0] {
		t.Errorf("expected the saved list back, got %+v", foundList)
	}
}

// T5: no file is fs.ErrNotExist; a file that is not JSON is an error; a failed write is an error.
func TestModelPriceRepositoryReportsMissingCorruptAndUnwritableFiles(t *testing.T) {
	t.Run("missing", func(t *testing.T) {
		_, err := sharedrepositories.NewModelPriceRepository(storage.NewMemoryFileStore()).FindModelPrices()

		if !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("expected fs.ErrNotExist, got %v", err)
		}
	})
	t.Run("corrupt", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		if err := fileStore.WriteFile("cache/model_prices.json", []byte("{not json")); err != nil {
			t.Fatal(err)
		}

		_, err := sharedrepositories.NewModelPriceRepository(fileStore).FindModelPrices()

		if err == nil || errors.Is(err, fs.ErrNotExist) {
			t.Errorf("expected a decode error, got %v", err)
		}
	})
	t.Run("unwritable", func(t *testing.T) {
		repository := sharedrepositories.NewModelPriceRepository(modelPriceWriteFailingStore{storage.NewMemoryFileStore()})

		err := repository.SaveModelPrices(types.ModelPriceList{})

		if !errors.Is(err, testutil.ErrDiskFull) {
			t.Errorf("expected the disk error, got %v", err)
		}
	})
}
