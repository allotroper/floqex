package s3

type Disk struct{}

func (d Disk) Get(fileToGet string) ([]byte, error) {
	// TODO
	return nil, nil
}

func (d Disk) Put(data []byte, to string) error {
	// TODO
	return nil
}

func (d Disk) Exists(fileToCheck string) bool {
	// TODO
	return false
}

func (d Disk) Url(to string) string {
	// TODO
	return to
}

func (d Disk) Path(in string) string {
	// TODO
	return in
}

func (d Disk) Delete(fileToDelete string) error {
	// TODO
	return nil
}
