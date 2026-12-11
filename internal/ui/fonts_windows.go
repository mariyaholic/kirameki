//go:build windows

package ui

import (
	"errors"
	"math"
	"unsafe"
)

var iidDWriteFactory5 = guid("{958DB99A-BE2A-4F09-AF7D-65189803D1D3}")

func (d *nativeDevice) newFontSet(files ...[]byte) (*FontSet, error) {
	if len(files) == 0 {
		return &FontSet{}, nil
	}
	var factory, loader, builder, set, collection *comObject
	if err := d.write.query(&iidDWriteFactory5, &factory); err != nil {
		return nil, err
	}
	defer factory.release()
	if err := checkHR("IDWriteFactory5.CreateInMemoryFontFileLoader", factory.call(44, uintptr(unsafe.Pointer(&loader)))); err != nil {
		return nil, err
	}
	if err := checkHR("IDWriteFactory.RegisterFontFileLoader", factory.call(13, uintptr(unsafe.Pointer(loader)))); err != nil {
		loader.release()
		return nil, err
	}
	// The collection owns one factory reference and the loader registration.
	factory.call(1)
	fonts := &FontSet{cleanup: func() {
		factory.call(14, uintptr(unsafe.Pointer(loader)))
		loader.release()
		factory.release()
	}}
	success := false
	defer func() {
		if !success {
			fonts.Release()
		}
	}()
	if err := checkHR("IDWriteFactory5.CreateFontSetBuilder", factory.call(43, uintptr(unsafe.Pointer(&builder)))); err != nil {
		return nil, err
	}
	defer builder.release()
	for _, data := range files {
		if err := addFontFile(factory, loader, builder, data); err != nil {
			return nil, err
		}
	}
	if err := checkHR("IDWriteFontSetBuilder.CreateFontSet", builder.call(6, uintptr(unsafe.Pointer(&set)))); err != nil {
		return nil, err
	}
	defer set.release()
	if err := checkHR("IDWriteFactory3.CreateFontCollectionFromFontSet", factory.call(37, uintptr(unsafe.Pointer(set)),
		uintptr(unsafe.Pointer(&collection)))); err != nil {
		return nil, err
	}
	fonts.resource = collection
	success = true
	return fonts, nil
}

func addFontFile(factory, loader, builder *comObject, data []byte) error {
	if len(data) == 0 || uint64(len(data)) > math.MaxUint32 {
		return errors.New("invalid font byte length")
	}
	bytes := unsafe.Pointer(&data[0])
	size := uint64(len(data))
	container := factory.call(46, uintptr(bytes), uintptr(size)) // AnalyzeContainerType
	if container != 0 {
		var stream *comObject
		if err := checkHR("IDWriteFactory5.UnpackFontFile", factory.call(47, container, uintptr(bytes), uintptr(size),
			uintptr(unsafe.Pointer(&stream)))); err != nil {
			return err
		}
		defer stream.release()
		if err := checkHR("IDWriteFontFileStream.GetFileSize", stream.call(5, uintptr(unsafe.Pointer(&size)))); err != nil {
			return err
		}
		if size == 0 || size > math.MaxUint32 {
			return errors.New("invalid unpacked font byte length")
		}
		var fragment unsafe.Pointer
		if err := checkHR("IDWriteFontFileStream.ReadFileFragment", stream.call(3, uintptr(unsafe.Pointer(&bytes)), 0, uintptr(size),
			uintptr(unsafe.Pointer(&fragment)))); err != nil {
			return err
		}
		defer stream.call(4, uintptr(fragment))
	}
	var file *comObject
	// A nil owner tells DirectWrite to copy the supplied bytes.
	if err := checkHR("IDWriteInMemoryFontFileLoader.CreateInMemoryFontFileReference", loader.call(4, uintptr(unsafe.Pointer(factory)),
		uintptr(bytes), uintptr(size), 0, uintptr(unsafe.Pointer(&file)))); err != nil {
		return err
	}
	defer file.release()
	return checkHR("IDWriteFontSetBuilder1.AddFontFile", builder.call(7, uintptr(unsafe.Pointer(file))))
}
