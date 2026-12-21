package methodfile

type Worker struct{}

func (Worker) Beside() {}

type List[T any] struct{ items []T }

func (l *List[T]) Beside() {}
