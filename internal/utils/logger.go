package utils

import (
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"time"
)

type LogLevel int

const (
	DEBUG LogLevel = iota
	INFO
	WARN
	ERROR
	FATAL
)

func (l LogLevel) String() string {
	switch l {
	case DEBUG:
		return "DEBUG"
	case INFO:
		return "INFO"
	case WARN:
		return "WARN"
	case ERROR:
		return "ERROR"
	case FATAL:
		return "FATAL"
	default:
		return "UNKNOWN"
	}
}

type Logger struct {
	level    LogLevel
	logger   *log.Logger
	debugLog *log.Logger
	infoLog  *log.Logger
	warnLog  *log.Logger
	errorLog *log.Logger
	fatalLog *log.Logger
}

func NewLogger(levelStr string) *Logger {
	level := parseLogLevel(levelStr)

	// Create log file
	logFile, err := os.OpenFile("logs/monitor.log", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0666)
	if err != nil {
		log.Printf("Failed to open log file, using stdout: %v", err)
		logFile = nil
	}

	var writer io.Writer
	if logFile != nil {
		writer = io.MultiWriter(os.Stdout, logFile)
	} else {
		writer = os.Stdout
	}

	return &Logger{
		level:    level,
		logger:   log.New(writer, "", 0),
		debugLog: log.New(writer, "", 0),
		infoLog:  log.New(writer, "", 0),
		warnLog:  log.New(writer, "", 0),
		errorLog: log.New(io.MultiWriter(os.Stderr, writer), "", 0),
		fatalLog: log.New(io.MultiWriter(os.Stderr, writer), "", 0),
	}
}

func parseLogLevel(levelStr string) LogLevel {
	switch strings.ToLower(levelStr) {
	case "debug":
		return DEBUG
	case "info":
		return INFO
	case "warn", "warning":
		return WARN
	case "error":
		return ERROR
	case "fatal":
		return FATAL
	default:
		return INFO
	}
}

func (l *Logger) formatMessage(level LogLevel, site string, format string, v ...interface{}) string {
	timestamp := time.Now().Format("2006-01-02 15:04:05")
	msg := fmt.Sprintf(format, v...)

	if site != "" {
		return fmt.Sprintf("[%s] [%s] [%s] %s", timestamp, level.String(), site, msg)
	}
	return fmt.Sprintf("[%s] [%s] %s", timestamp, level.String(), msg)
}

func (l *Logger) Debug(format string, v ...interface{}) {
	if l.level <= DEBUG {
		l.debugLog.Println(l.formatMessage(DEBUG, "", format, v...))
	}
}

func (l *Logger) DebugSite(site string, format string, v ...interface{}) {
	if l.level <= DEBUG {
		l.debugLog.Println(l.formatMessage(DEBUG, site, format, v...))
	}
}

func (l *Logger) Info(format string, v ...interface{}) {
	if l.level <= INFO {
		l.infoLog.Println(l.formatMessage(INFO, "", format, v...))
	}
}

func (l *Logger) InfoSite(site string, format string, v ...interface{}) {
	if l.level <= INFO {
		l.infoLog.Println(l.formatMessage(INFO, site, format, v...))
	}
}

func (l *Logger) Warn(format string, v ...interface{}) {
	if l.level <= WARN {
		l.warnLog.Println(l.formatMessage(WARN, "", format, v...))
	}
}

func (l *Logger) WarnSite(site string, format string, v ...interface{}) {
	if l.level <= WARN {
		l.warnLog.Println(l.formatMessage(WARN, site, format, v...))
	}
}

func (l *Logger) Error(format string, v ...interface{}) {
	if l.level <= ERROR {
		l.errorLog.Println(l.formatMessage(ERROR, "", format, v...))
	}
}

func (l *Logger) ErrorSite(site string, format string, v ...interface{}) {
	if l.level <= ERROR {
		l.errorLog.Println(l.formatMessage(ERROR, site, format, v...))
	}
}

func (l *Logger) Fatal(format string, v ...interface{}) {
	l.fatalLog.Println(l.formatMessage(FATAL, "", format, v...))
	os.Exit(1)
}

func (l *Logger) FatalSite(site string, format string, v ...interface{}) {
	l.fatalLog.Println(l.formatMessage(FATAL, site, format, v...))
	os.Exit(1)
}
