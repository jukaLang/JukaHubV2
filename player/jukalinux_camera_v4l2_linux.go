//go:build linux

package main

// jukalinux_camera_v4l2_linux.go — a camera on Linux: V4L2 capture from a
// /dev/video* node into raw frames for jukalinux_camera.go.
//
// The device is opened non-blocking, asked for MJPEG (a JPEG per frame) and
// then YUYV, given four memory-mapped buffers, and streamed. The reader
// copies one frame at a time out of the mapping, queues the buffer back, and
// delivers at most one frame every jlxV4L2FrameEvery, so a 30 fps camera does
// not redraw the desktop 30 times a second. A stop closes the stream, unmaps
// the buffers and closes the device.

import (
	"errors"
	"fmt"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	jlxV4L2BufferCount = 4
	jlxV4L2FrameEvery  = 66 * time.Millisecond
)

type jlxV4L2Stream struct {
	fd     int
	ws     int
	maps   [][]byte
	format uint32
	width  int
	height int
	stride int

	frames chan jlxCameraRaw
	stop   chan struct{}
	done   chan struct{}
	once   sync.Once
	errMu  sync.Mutex
	err    error
}

func platformCameraOpen(path string) (jlxCameraSource, error) {
	return jlxV4L2Open(path)
}

func jlxV4L2Ioctl(fd int, req uint32, buf []byte) error {
	var p uintptr
	if len(buf) > 0 {
		p = uintptr(unsafe.Pointer(&buf[0]))
	}
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), uintptr(req), p)
	if errno != 0 {
		return errno
	}
	return nil
}

func jlxV4L2Open(path string) (_ *jlxV4L2Stream, err error) {
	fd, err := unix.Open(path, unix.O_RDWR|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	ws := jlxV4L2WordSize()
	var maps [][]byte
	ok := false
	defer func() {
		if ok {
			return
		}
		for _, m := range maps {
			_ = unix.Munmap(m)
		}
		_ = unix.Close(fd)
	}()

	capBuf := make([]byte, jlxV4L2CapSize)
	if err := jlxV4L2Ioctl(fd, jlxV4L2ReqQueryCap(), capBuf); err != nil {
		return nil, fmt.Errorf("query capabilities: %w", err)
	}
	caps := jlxV4L2Capabilities(capBuf)
	if caps&jlxV4L2CapVideoCapture == 0 {
		return nil, errors.New("not a video capture device")
	}
	if caps&jlxV4L2CapStreaming == 0 {
		return nil, errors.New("the device cannot stream video")
	}

	width, height, format, stride, err := jlxV4L2NegotiateFormat(fd, ws)
	if err != nil {
		return nil, err
	}

	rb := make([]byte, jlxV4L2ReqBufsSize)
	jlxV4L2SetReqBufs(rb, jlxV4L2BufferCount)
	if err := jlxV4L2Ioctl(fd, jlxV4L2ReqReqBufs(), rb); err != nil {
		return nil, fmt.Errorf("request buffers: %w", err)
	}
	count := int(jlxV4L2ReqBufsCount(rb))
	if count <= 0 {
		return nil, errors.New("the device gave no capture buffers")
	}
	if count > 16 {
		count = 16
	}

	bufSize := jlxV4L2BufferSize(ws)
	for i := 0; i < count; i++ {
		qb := make([]byte, bufSize)
		jlxV4L2SetBuf(qb, ws, uint32(i), jlxV4L2TypeVideoCapture, jlxV4L2MemMmap)
		if err := jlxV4L2Ioctl(fd, jlxV4L2ReqBuf(jlxV4L2BufQuery, ws), qb); err != nil {
			return nil, fmt.Errorf("query buffer %d: %w", i, err)
		}
		_, _, _, _, length, offset := jlxV4L2BufFields(qb, ws)
		if length == 0 {
			return nil, fmt.Errorf("buffer %d is empty", i)
		}
		data, err := unix.Mmap(fd, int64(offset), int(length), unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
		if err != nil {
			return nil, fmt.Errorf("map buffer %d: %w", i, err)
		}
		maps = append(maps, data)
	}

	for i := range maps {
		qb := make([]byte, bufSize)
		jlxV4L2SetBuf(qb, ws, uint32(i), jlxV4L2TypeVideoCapture, jlxV4L2MemMmap)
		if err := jlxV4L2Ioctl(fd, jlxV4L2ReqBuf(jlxV4L2BufQueue, ws), qb); err != nil {
			return nil, fmt.Errorf("queue buffer %d: %w", i, err)
		}
	}
	sb := make([]byte, 4)
	jlxV4L2StreamType(sb)
	if err := jlxV4L2Ioctl(fd, jlxV4L2ReqStream(true), sb); err != nil {
		return nil, fmt.Errorf("start streaming: %w", err)
	}

	st := &jlxV4L2Stream{
		fd: fd, ws: ws, maps: maps, format: format, width: width, height: height, stride: stride,
		frames: make(chan jlxCameraRaw, 1), stop: make(chan struct{}), done: make(chan struct{}),
	}
	ok = true
	go st.run()
	return st, nil
}

// jlxV4L2NegotiateFormat asks for MJPEG, then YUYV, and takes what the
// driver answers if it is one of those two.
func jlxV4L2NegotiateFormat(fd, ws int) (width, height int, format uint32, stride int, err error) {
	try := func(want uint32) (int, int, uint32, int, error) {
		fb := make([]byte, jlxV4L2FormatSize(ws))
		jlxV4L2SetFormat(fb, ws, 640, 480, want, jlxV4L2FieldAny)
		if err := jlxV4L2Ioctl(fd, jlxV4L2ReqFmtSet(ws), fb); err != nil {
			return 0, 0, 0, 0, err
		}
		w, h, pixfmt, _, line, _ := jlxV4L2FormatFields(fb, ws)
		if pixfmt != jlxV4L2PixMJPEG && pixfmt != jlxV4L2PixYUYV {
			return 0, 0, 0, 0, fmt.Errorf("unsupported pixel format %q", jlxV4L2FourCC(pixfmt))
		}
		if w <= 0 || h <= 0 || w > 4096 || h > 4096 {
			return 0, 0, 0, 0, fmt.Errorf("unsupported picture size %dx%d", w, h)
		}
		if pixfmt == jlxV4L2PixYUYV {
			if line == 0 || int(line) < w*2 {
				line = uint32(w * 2)
			}
		}
		return w, h, pixfmt, int(line), nil
	}
	w, h, f, line, err := try(jlxV4L2PixMJPEG)
	if err == nil {
		return w, h, f, line, nil
	}
	w, h, f, line, err = try(jlxV4L2PixYUYV)
	if err != nil {
		return 0, 0, 0, 0, fmt.Errorf("set format: %w", err)
	}
	return w, h, f, line, nil
}

func (s *jlxV4L2Stream) run() {
	defer close(s.done)
	defer close(s.frames)
	defer s.release()
	bufSize := jlxV4L2BufferSize(s.ws)
	db := make([]byte, bufSize)
	rq := make([]byte, bufSize)
	wait := time.NewTimer(time.Hour)
	if !wait.Stop() {
		<-wait.C
	}
	defer wait.Stop()
	var last time.Time
	for {
		select {
		case <-s.stop:
			return
		default:
		}
		jlxV4L2SetBuf(db, s.ws, 0, jlxV4L2TypeVideoCapture, jlxV4L2MemMmap)
		err := jlxV4L2Ioctl(s.fd, jlxV4L2ReqBuf(jlxV4L2BufDequeue, s.ws), db)
		if err != nil {
			if errno, ok := err.(unix.Errno); ok && (errno == unix.EAGAIN || errno == unix.EINTR) {
				wait.Reset(8 * time.Millisecond)
				select {
				case <-s.stop:
					return
				case <-wait.C:
				}
				continue
			}
			s.setErr(fmt.Errorf("read: %w", err))
			return
		}
		index, used, flags, _, _, _ := jlxV4L2BufFields(db, s.ws)
		if int(index) >= len(s.maps) {
			s.setErr(fmt.Errorf("the device returned buffer %d of %d", index, len(s.maps)))
			return
		}
		data := s.maps[int(index)]
		if int(used) > len(data) {
			used = uint32(len(data))
		}
		now := time.Now()
		deliver := flags&jlxV4L2BufFlagError == 0 && used > 0 && (last.IsZero() || now.Sub(last) >= jlxV4L2FrameEvery)
		var payload []byte
		if deliver {
			payload = append([]byte(nil), data[:used]...)
		}
		jlxV4L2SetBuf(rq, s.ws, index, jlxV4L2TypeVideoCapture, jlxV4L2MemMmap)
		if err := jlxV4L2Ioctl(s.fd, jlxV4L2ReqBuf(jlxV4L2BufQueue, s.ws), rq); err != nil {
			s.setErr(fmt.Errorf("queue: %w", err))
			return
		}
		if payload == nil {
			continue
		}
		last = now
		raw := jlxCameraRaw{data: payload, w: s.width, h: s.height, stride: s.stride}
		if s.format == jlxV4L2PixMJPEG {
			raw.format = "mjpeg"
		} else {
			raw.format = "yuyv"
		}
		select {
		case s.frames <- raw:
		default:
			select {
			case <-s.frames:
			default:
			}
			select {
			case s.frames <- raw:
			default:
			}
		}
	}
}

func (s *jlxV4L2Stream) release() {
	sb := make([]byte, 4)
	jlxV4L2StreamType(sb)
	_ = jlxV4L2Ioctl(s.fd, jlxV4L2ReqStream(false), sb)
	for _, m := range s.maps {
		_ = unix.Munmap(m)
	}
	s.maps = nil
	_ = unix.Close(s.fd)
}

func (s *jlxV4L2Stream) setErr(err error) {
	s.errMu.Lock()
	if s.err == nil {
		s.err = err
	}
	s.errMu.Unlock()
}

func (s *jlxV4L2Stream) Error() error {
	s.errMu.Lock()
	defer s.errMu.Unlock()
	return s.err
}

func (s *jlxV4L2Stream) Frames() <-chan jlxCameraRaw {
	return s.frames
}

func (s *jlxV4L2Stream) Close() {
	s.once.Do(func() { close(s.stop) })
	<-s.done
}
