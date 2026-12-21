package methodfile

func (Worker) Value() {} // want `method Worker.Value must be declared in worker.go, beside its type`

func (*Worker) Pointer() {} // want `method Worker.Pointer must be declared in worker.go, beside its type`

func (l *List[T]) Generic() {} // want `method List.Generic must be declared in worker.go, beside its type`

func (Message) Handwritten() {} // want `method Message.Handwritten must be declared in zz_generated.go, beside its type`

func Function(Worker) {}
