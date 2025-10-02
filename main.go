package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"log"
	"math"
	"os"
	"path/filepath"

	xdraw "golang.org/x/image/draw"
)

const (
	trimThreshold = 8
	minPixel      = 50
	quality       = 100
	targetW       = 1920
	targetH       = 1080
	padding       = 100
)

// CombineImagesFromFiles takes a list of image file paths and combines them into one image,
// returning the combined image as JPEG bytes.
func CombineImagesFromFiles(filenames []string) ([]byte, error) {
	if len(filenames) == 0 {
		return nil, fmt.Errorf("no filenames provided")
	}

	var images []image.Image
	var origWidths []int
	var origHeights []int

	minHeight := int(^uint(0) >> 1) // Max int

	for _, fname := range filenames {
		img, err := loadImageFromFile(fname)
		if err != nil {
			log.Printf("Warning: Failed to load image %s: %v", fname, err)
			continue
		}

		trimmed := trimWhitespace(img, trimThreshold)
		images = append(images, trimmed)

		b := trimmed.Bounds()
		w, h := b.Dx(), b.Dy()
		origWidths = append(origWidths, w)
		origHeights = append(origHeights, h)

		if h < minHeight {
			minHeight = h
		}
	}

	if len(images) == 0 {
		return nil, fmt.Errorf("no valid images to combine")
	}

	// Compute spacing
	var sumScaledW float64
	for i := range images {
		scale := float64(minHeight) / float64(origHeights[i])
		sumScaledW += float64(origWidths[i]) * scale
	}
	avgScaledW := sumScaledW / float64(len(images))
	spacing := int(math.Round(math.Min(minPixel, math.Max(0, 0.05*avgScaledW))))

	// Scale all images to same height
	var scaledImages []*image.RGBA
	totalWidth := 0
	for _, img := range images {
		scaled := scaleImageToHeight(img, minHeight)
		scaledImages = append(scaledImages, scaled)
		totalWidth += scaled.Bounds().Dx()
	}

	if len(scaledImages) > 1 {
		totalWidth += spacing * (len(scaledImages) - 1)
	}

	combined := image.NewRGBA(image.Rect(0, 0, totalWidth, minHeight))

	white := image.NewUniform(image.White)
	draw.Draw(combined, combined.Bounds(), white, image.Point{}, draw.Src)

	currentX := 0
	for i, scaled := range scaledImages {
		draw.Draw(combined,
			image.Rect(currentX, 0, currentX+scaled.Bounds().Dx(), minHeight),
			scaled,
			image.Point{},
			draw.Over)
		currentX += scaled.Bounds().Dx()
		if i < len(scaledImages)-1 {
			currentX += spacing
		}
	}

	// Scale the combined image to 1920x1080
	combinedBounds := combined.Bounds()
	combinedW := combinedBounds.Dx()
	combinedH := combinedBounds.Dy()

	contentW := targetW - 2*padding
	contentH := targetH - 2*padding
	if contentW <= 0 || contentH <= 0 {
		return nil, fmt.Errorf("invalid target size or padding")
	}

	scale := math.Min(math.Min(float64(contentW)/float64(combinedW), float64(contentH)/float64(combinedH)), 1)
	scaledW := int(math.Max(1, math.Round(float64(combinedW)*scale)))
	scaledH := int(math.Max(1, math.Round(float64(combinedH)*scale)))

	scaledFinal := scaleImage(combined, scaledW, scaledH)

	finalCanvas := image.NewRGBA(image.Rect(0, 0, targetW, targetH))
	draw.Draw(finalCanvas, finalCanvas.Bounds(), white, image.Point{}, draw.Src)

	// Center inside the padded area
	offsetX := padding + (contentW-scaledW)/2
	offsetY := padding + (contentH-scaledH)/2
	draw.Draw(finalCanvas,
		image.Rect(offsetX, offsetY, offsetX+scaledW, offsetY+scaledH),
		scaledFinal,
		image.Point{},
		draw.Over,
	)

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, finalCanvas, &jpeg.Options{Quality: quality}); err != nil {
		return nil, fmt.Errorf("failed to encode combined image: %w", err)
	}

	return buf.Bytes(), nil
}

func loadImageFromFile(filename string) (image.Image, error) {
	file, err := os.Open(filename)
	if err != nil {
		return nil, fmt.Errorf("failed to open file: %w", err)
	}
	defer file.Close()

	img, _, err := image.Decode(file)
	if err != nil {
		return nil, fmt.Errorf("failed to decode image: %w", err)
	}

	return img, nil
}

func trimWhitespace(img image.Image, threshold uint8) image.Image {
	b := img.Bounds()
	minX, minY := b.Max.X, b.Max.Y
	maxX, maxY := b.Min.X, b.Min.Y

	isNearWhite := func(c color.Color) bool {
		r, g, b, a := c.RGBA()
		if a == 0 {
			return true
		}
		rr := uint8(r >> 8)
		gg := uint8(g >> 8)
		bb := uint8(b >> 8)
		return rr >= 255-threshold && gg >= 255-threshold && bb >= 255-threshold
	}

	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if !isNearWhite(img.At(x, y)) {
				if x < minX {
					minX = x
				}
				if y < minY {
					minY = y
				}
				if x+1 > maxX {
					maxX = x + 1
				}
				if y+1 > maxY {
					maxY = y + 1
				}
			}
		}
	}

	if minX >= maxX || minY >= maxY {
		return img
	}

	return img.(interface {
		SubImage(r image.Rectangle) image.Image
	}).SubImage(image.Rect(minX, minY, maxX, maxY))
}

func scaleImageToHeight(img image.Image, targetHeight int) *image.RGBA {
	bounds := img.Bounds()
	originalWidth := bounds.Dx()
	originalHeight := bounds.Dy()

	newWidth := (originalWidth * targetHeight) / originalHeight

	dst := image.NewRGBA(image.Rect(0, 0, newWidth, targetHeight))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, bounds, xdraw.Over, nil)
	return dst
}

func scaleImage(img image.Image, newWidth, newHeight int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, newWidth, newHeight))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, img.Bounds(), xdraw.Over, nil)
	return dst
}

type Config struct {
	FolderPath string   `json:"folder_path"`
	Filenames  []string `json:"filenames"`
	OutputFile string   `json:"output_file"`
}

func main() {
	configFile := "config.json"
	if len(os.Args) > 1 {
		configFile = os.Args[1]
	}

	data, err := os.ReadFile(configFile)
	if err != nil {
		fmt.Printf("❌ Failed to read config file (%s): %v\n", configFile, err)
		os.Exit(1)
	}

	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		fmt.Printf("❌ Failed to parse JSON: %v\n", err)
		os.Exit(1)
	}

	if cfg.FolderPath == "" || len(cfg.Filenames) == 0 || cfg.OutputFile == "" {
		fmt.Println("❌ Invalid config: must include folder_path, filenames, and output_file")
		os.Exit(1)
	}

	var filePaths []string
	for _, fname := range cfg.Filenames {
		filePaths = append(filePaths, filepath.Join(cfg.FolderPath, fname))
	}

	fmt.Println("🔄 Combining images...")
	outputBytes, err := CombineImagesFromFiles(filePaths)
	if err != nil {
		fmt.Printf("❌ Error combining images: %v\n", err)
		os.Exit(1)
	}

	outputDir := filepath.Dir(cfg.OutputFile)
	if err := os.MkdirAll(outputDir, 0755); err != nil {
		fmt.Printf("❌ Failed to create output directory: %v\n", err)
		os.Exit(1)
	}

	if err := os.WriteFile(cfg.OutputFile, outputBytes, 0644); err != nil {
		fmt.Printf("❌ Failed to save output file: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("✅ Combined image saved to: %s\n", cfg.OutputFile)
}
