package settingfile

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

var relationRecordList = mappingList{
	field: domain.FieldRelationRecords,
	keys:  domain.RelationRecordKeys,
	item:  domain.FieldRelationRecordItem,
	key:   domain.FieldRelationRecord,
}

// ReadRelationRecords は、path の関連の記録ファイル（YAML）を読み、検証して返す。ファイルが無ければ、記録は無い。
// 誤りは、設定ファイルと同じく、行と列を付けて全部返す（*InvalidSettingError）。
func (*Reader) ReadRelationRecords(_ context.Context, path string) (domain.RelationRecords, error) {
	data, err := os.ReadFile(filepath.Clean(path))
	if errors.Is(err, fs.ErrNotExist) {
		return domain.RelationRecords{}, nil
	}

	if err != nil {
		return domain.RelationRecords{}, fmt.Errorf("read file: %w", err)
	}

	w, d, ok := walkRecords(path, data)
	if !ok {
		return domain.RelationRecords{}, &InvalidSettingError{Diagnostics: []Diagnostic{d}}
	}

	records, err := domain.NewRelationRecords(w.relationRecords)
	w.addDomainErrorsSkippingTypeErrored(err)

	if len(w.diagnostics) > 0 {
		return domain.RelationRecords{}, w.invalidSettingError()
	}

	return records, nil
}

// LocateRelationRecords は、記録をスキーマと照らした誤り（*domain.FieldError をまとめたもの）に、path の記録ファイルの
// 行と列を付けて返す。記録ファイルを読み直して、項目の場所を探す。読み直せなければ err をそのまま返す。
func (*Reader) LocateRelationRecords(_ context.Context, path string, err error) error {
	data, readErr := os.ReadFile(filepath.Clean(path))
	if readErr != nil {
		return err
	}

	w, _, ok := walkRecords(path, data)
	if !ok {
		return err
	}

	w.diagnostics = nil
	w.addDomainErrorsSkippingTypeErrored(err)

	return w.invalidSettingError()
}

// walkRecords は、関連の記録ファイルの YAML を読み、記録の値と場所を集める。YAML として読めなければ、その誤りを返す。
func walkRecords(path string, data []byte) (*walker, Diagnostic, bool) {
	doc, d, ok := decodeSingleDocument(path, data)
	if !ok {
		return nil, d, false
	}

	w := &walker{
		path:        path,
		values:      map[string]string{},
		lists:       map[string][]string{},
		positions:   map[string]position{},
		typeErrored: map[string]bool{},
	}

	var root *yaml.Node
	if doc.Kind == yaml.DocumentNode && len(doc.Content) > 0 {
		root = doc.Content[0]
	}

	switch {
	case root == nil || isNull(root):
		return w, Diagnostic{}, true
	case root.Kind != yaml.MappingNode:
		w.add(position{line: root.Line, column: root.Column}, rootField, ErrNotMapping)

		return w, Diagnostic{}, true
	}

	w.eachPair(root, rootField, func(key string, k, v *yaml.Node) bool {
		if key != domain.FieldRelationRecords {
			return false
		}

		w.walkMappingList(relationRecordList, k, v, func(n int) {
			w.relationRecords = make([]domain.RelationRecordParams, n)
		}, w.walkRelationRecord)

		return true
	})

	return w, Diagnostic{}, true
}

func (w *walker) walkRelationRecord(i int, item *yaml.Node) {
	w.positions[domain.FieldRelationRecordItem(i)] = position{line: item.Line, column: item.Column}
	written := map[string]bool{}

	w.eachPair(item, domain.FieldRelationRecordItem(i), func(key string, k, v *yaml.Node) bool {
		if !slices.Contains(domain.RelationRecordKeys, key) {
			return false
		}

		w.walkLeafNullAtKey(domain.FieldRelationRecord(i, key), k, v)

		written[key] = true

		return true
	})

	w.skipMergedKeys(relationRecordList, i, item, written)

	value := func(key string) string { return w.values[domain.FieldRelationRecord(i, key)] }
	w.relationRecords[i] = domain.RelationRecordParams{
		Schema:           value(domain.RelationRecordKeySchema),
		Table:            value(domain.RelationRecordKeyTable),
		Column:           value(domain.RelationRecordKeyColumn),
		ReferencedSchema: value(domain.RelationRecordKeyReferencedSchema),
		ReferencedTable:  value(domain.RelationRecordKeyReferencedTable),
		ReferencedColumn: value(domain.RelationRecordKeyReferencedColumn),
		State:            value(domain.RelationRecordKeyState),
		Reason:           value(domain.RelationRecordKeyReason),
	}
}
