package main

import (
	"os"
	"path/filepath"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"gopkg.in/natefinch/lumberjack.v2"
)

func newLogger(c logConfig) (*zap.Logger, func(), error) {
	var level zapcore.Level
	if err := level.UnmarshalText([]byte(c.Level)); err != nil {
		return nil, nil, err
	}
	outputs := []zapcore.WriteSyncer{zapcore.Lock(zapcore.AddSync(os.Stderr))}
	var rotating *lumberjack.Logger
	if c.File != "" {
		if err := os.MkdirAll(filepath.Dir(c.File), 0700); err != nil {
			return nil, nil, err
		}
		f, err := os.OpenFile(c.File, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
		if err != nil {
			return nil, nil, err
		}
		if err := f.Close(); err != nil {
			return nil, nil, err
		}
		rotating = &lumberjack.Logger{Filename: c.File, MaxSize: c.MaxSizeMB, MaxBackups: c.MaxBackups, MaxAge: c.MaxAgeDays, Compress: c.Compress}
		outputs = append(outputs, zapcore.AddSync(rotating))
	}
	encoder := zap.NewProductionEncoderConfig()
	encoder.TimeKey = "time"
	encoder.EncodeTime = zapcore.ISO8601TimeEncoder
	logger := zap.New(zapcore.NewCore(zapcore.NewJSONEncoder(encoder), zapcore.NewMultiWriteSyncer(outputs...), level))
	return logger, func() {
		_ = logger.Sync()
		if rotating != nil {
			_ = rotating.Close()
		}
	}, nil
}
