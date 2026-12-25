package store

type Hit struct {
	ID                        string
	File                      int64
	Name, Hash, Path, Content string
	Start, End                int
	Score                     float64
}
