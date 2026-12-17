package sharedrepositories

import (
	"encoding/json"

	"harness_cli/internal/types"
)

// ModelPricesFileName is where the downloaded price list lives inside the user's own Forge folder.
const ModelPricesFileName = "cache/model_prices.json"

type modelPriceRepository struct {
	fileStore types.FileStore
}

// NewModelPriceRepository creates a ModelPriceRepository on top of any FileStore.
func NewModelPriceRepository(fileStore types.FileStore) types.ModelPriceRepository {
	return &modelPriceRepository{fileStore: fileStore}
}

// SaveModelPrices writes the whole list as pretty JSON.
func (repository *modelPriceRepository) SaveModelPrices(prices types.ModelPriceList) error {
	data, err := EncodePrettyJSON(prices)
	if err != nil {
		return err
	}
	return repository.fileStore.WriteFile(ModelPricesFileName, data)
}

// FindModelPrices reads the list. A missing file returns an error matching fs.ErrNotExist.
func (repository *modelPriceRepository) FindModelPrices() (types.ModelPriceList, error) {
	data, err := repository.fileStore.ReadFile(ModelPricesFileName)
	if err != nil {
		return types.ModelPriceList{}, err
	}
	var prices types.ModelPriceList
	if err := json.Unmarshal(data, &prices); err != nil {
		return types.ModelPriceList{}, err
	}
	return prices, nil
}
