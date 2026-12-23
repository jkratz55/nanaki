package httpapi

import "github.com/google/uuid"

const defaultPageSize = 25

// paging is which part of a list a client wants.
type paging struct {
	number, size int
}

func newPaging(number, size *int) paging {
	p := paging{number: 1, size: defaultPageSize}
	if number != nil {
		p.number = *number
	}
	if size != nil {
		p.size = *size
	}
	return p
}

// skip returns how many entries come before the page. The contract limits both factors.
func (p paging) skip() int {
	return (p.number - 1) * p.size
}

// pageOf returns the rows on the page. It is for short lists that are read as a whole.
func pageOf[Row any](p paging, rows []Row) []Row {
	start := min(p.skip(), len(rows))
	return rows[start:min(start+p.size, len(rows))]
}

// convert applies toItem to all rows. The result is never nil, which would be null in
// JSON.
func convert[Row, Item any](rows []Row, toItem func(Row) Item) []Item {
	items := make([]Item, len(rows))
	for i, row := range rows {
		items[i] = toItem(row)
	}
	return items
}

// parseID converts an ID from the database, where it has the type uuid.
func parseID(id string) uuid.UUID {
	return uuid.MustParse(id)
}

// parseOptionalID is parseID for an ID that may be missing.
func parseOptionalID(id *string) *uuid.UUID {
	if id == nil {
		return nil
	}
	return new(parseID(*id))
}

// optionalID converts an ID from a request that may not contain it.
func optionalID(id *uuid.UUID) *string {
	if id == nil {
		return nil
	}
	return new(id.String())
}
