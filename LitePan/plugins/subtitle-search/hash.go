package main

import (
	"context"
	"crypto/md5"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

const (
	minHashFileSize     = 0xf000
	maxRangeConcurrency = 3
)

type rangeSpec struct {
	Start  int64
	Length int64
}

func computeShooterHash(ctx context.Context, env pluginEnv, accountID int64, fileID string, size int64) (string, error) {
	ranges, err := shooterRanges(size)
	if err != nil {
		return "", err
	}
	chunks, err := readRanges(ctx, env, accountID, fileID, ranges)
	if err != nil {
		return "", err
	}
	parts := make([]string, 0, len(chunks))
	for _, chunk := range chunks {
		sum := md5.Sum(chunk)
		parts = append(parts, hex.EncodeToString(sum[:]))
	}
	return joinHashParts(parts), nil
}

func computeThunderCID(ctx context.Context, env pluginEnv, accountID int64, fileID string, size int64) (string, error) {
	ranges, err := thunderRanges(size)
	if err != nil {
		return "", err
	}
	chunks, err := readRanges(ctx, env, accountID, fileID, ranges)
	if err != nil {
		return "", err
	}
	digest := sha1.New()
	for _, chunk := range chunks {
		_, _ = digest.Write(chunk)
	}
	return hexUpper(digest.Sum(nil)), nil
}

func shooterRanges(size int64) ([]rangeSpec, error) {
	if size < minHashFileSize {
		return nil, errors.New("文件小于 60 KiB，无法按射手协议采样哈希")
	}
	chunk := int64(4 * 1024)
	return []rangeSpec{
		{Start: 4 * 1024, Length: chunk},
		{Start: size / 3 * 2, Length: chunk},
		{Start: size / 3, Length: chunk},
		{Start: size - 8*1024, Length: chunk},
	}, nil
}

func thunderRanges(size int64) ([]rangeSpec, error) {
	if size < minHashFileSize {
		return nil, errors.New("文件小于 60 KiB，无法按迅雷协议采样 CID")
	}
	chunk := int64(0x5000)
	return []rangeSpec{
		{Start: 0, Length: chunk},
		{Start: size / 3, Length: chunk},
		{Start: size - chunk, Length: chunk},
	}, nil
}

func readRanges(ctx context.Context, env pluginEnv, accountID int64, fileID string, ranges []rangeSpec) ([][]byte, error) {
	if len(ranges) == 0 {
		return nil, errors.New("没有读取范围")
	}
	readCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	type result struct {
		index int
		data  []byte
		err   error
	}
	results := make(chan result, len(ranges))
	for index, item := range ranges {
		go func(index int, item rangeSpec) {
			if env.rangeGate != nil {
				env.rangeGate <- struct{}{}
				defer func() { <-env.rangeGate }()
			}
			data, err := env.readRange(readCtx, accountID, fileID, item.Start, item.Length)
			results <- result{index: index, data: data, err: err}
		}(index, item)
	}
	out := make([][]byte, len(ranges))
	var firstErr error
	for range ranges {
		item := <-results
		if item.err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("读取视频采样块失败：%w", item.err)
				cancel()
			}
			continue
		}
		out[item.index] = item.data
	}
	if firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}

func joinHashParts(parts []string) string {
	result := ""
	for _, part := range parts {
		if result != "" {
			result += ";"
		}
		result += part
	}
	return result
}

func hexUpper(data []byte) string {
	return strings.ToUpper(hex.EncodeToString(data))
}
