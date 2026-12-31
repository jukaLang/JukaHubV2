package main

// jukalinux_camera_v4l2.go — the V4L2 ABI the Linux camera source speaks:
// ioctl numbers and the fields of the few structs it passes.
//
// It has no build tag and makes no syscall, so jukalinux_camera_test.go can
// check the layout for 32-bit and 64-bit Linux on any machine. The sizes
// follow the userspace structs in linux/videodev2.h: v4l2_format is 208 bytes
// on a 64-bit build and 204 on a 32-bit one, and v4l2_buffer is 88 and 68.

import (
	"encoding/binary"
	"unsafe"
)

const (
	jlxV4L2TypeVideoCapture = 1
	jlxV4L2MemMmap          = 1
	jlxV4L2FieldAny         = 0

	jlxV4L2CapVideoCapture = 0x00000001
	jlxV4L2CapStreaming    = 0x04000000
	jlxV4L2CapDeviceCaps   = 0x80000000

	jlxV4L2PixMJPEG = 0x47504A4D // 'MJPG'
	jlxV4L2PixYUYV  = 0x56595559 // 'YUYV'

	jlxV4L2BufFlagError = 0x00000001

	jlxV4L2CapSize     = 104
	jlxV4L2ReqBufsSize = 20
	jlxV4L2BufQuery    = 9
	jlxV4L2BufQueue    = 15
	jlxV4L2BufDequeue  = 17
)

const (
	jlxV4L2IOCWrite     = 1
	jlxV4L2IOCRead      = 2
	jlxV4L2IOCReadWrite = 3
)

// jlxV4L2IOC is Linux's _IOC macro.
func jlxV4L2IOC(dir, typ, nr, size uint32) uint32 {
	return dir<<30 | size<<16 | typ<<8 | nr
}

// jlxV4L2WordSize is the size of a pointer and an unsigned long: 8 on a
// 64-bit Linux, 4 on a 32-bit one.
func jlxV4L2WordSize() int {
	return int(unsafe.Sizeof(uintptr(0)))
}

func jlxV4L2ReqQueryCap() uint32 {
	return jlxV4L2IOC(jlxV4L2IOCRead, 'V', 0, jlxV4L2CapSize)
}

func jlxV4L2ReqFmtSet(ws int) uint32 {
	return jlxV4L2IOC(jlxV4L2IOCReadWrite, 'V', 5, uint32(jlxV4L2FormatSize(ws)))
}

func jlxV4L2ReqReqBufs() uint32 {
	return jlxV4L2IOC(jlxV4L2IOCReadWrite, 'V', 8, jlxV4L2ReqBufsSize)
}

func jlxV4L2ReqBuf(nr uint32, ws int) uint32 {
	return jlxV4L2IOC(jlxV4L2IOCReadWrite, 'V', nr, uint32(jlxV4L2BufferSize(ws)))
}

func jlxV4L2ReqStream(on bool) uint32 {
	nr := uint32(19)
	if on {
		nr = 18
	}
	return jlxV4L2IOC(jlxV4L2IOCWrite, 'V', nr, 4)
}

// jlxV4L2FormatPixOffset is where the pix format starts in v4l2_format: after
// the type and, on a 64-bit build, its alignment padding.
func jlxV4L2FormatPixOffset(ws int) int {
	if ws >= 8 {
		return 8
	}
	return 4
}

func jlxV4L2FormatSize(ws int) int {
	return jlxV4L2FormatPixOffset(ws) + 200
}

func jlxV4L2PutU32(buf []byte, off int, v uint32) {
	binary.NativeEndian.PutUint32(buf[off:off+4], v)
}

func jlxV4L2U32(buf []byte, off int) uint32 {
	return binary.NativeEndian.Uint32(buf[off : off+4])
}

// jlxV4L2SetFormat fills a v4l2_format for a single-planar capture.
func jlxV4L2SetFormat(buf []byte, ws, width, height int, pixfmt, field uint32) {
	clear(buf)
	off := jlxV4L2FormatPixOffset(ws)
	jlxV4L2PutU32(buf, 0, jlxV4L2TypeVideoCapture)
	jlxV4L2PutU32(buf, off, uint32(width))
	jlxV4L2PutU32(buf, off+4, uint32(height))
	jlxV4L2PutU32(buf, off+8, pixfmt)
	jlxV4L2PutU32(buf, off+12, field)
}

// jlxV4L2FormatFields reads what the driver answered for a v4l2_format.
func jlxV4L2FormatFields(buf []byte, ws int) (width, height int, pixfmt, field, bytesPerLine, sizeImage uint32) {
	off := jlxV4L2FormatPixOffset(ws)
	width = int(jlxV4L2U32(buf, off))
	height = int(jlxV4L2U32(buf, off+4))
	pixfmt = jlxV4L2U32(buf, off+8)
	field = jlxV4L2U32(buf, off+12)
	bytesPerLine = jlxV4L2U32(buf, off+16)
	sizeImage = jlxV4L2U32(buf, off+20)
	return
}

func jlxV4L2BufferMemoryOffset(ws int) int {
	if ws >= 8 {
		return 60
	}
	return 48
}

func jlxV4L2BufferUnionOffset(ws int) int {
	if ws >= 8 {
		return 64
	}
	return 52
}

func jlxV4L2BufferLengthOffset(ws int) int {
	if ws >= 8 {
		return 72
	}
	return 56
}

func jlxV4L2BufferSize(ws int) int {
	if ws >= 8 {
		return 88
	}
	return 68
}

// jlxV4L2SetBuf fills the fields an application sets in a v4l2_buffer.
func jlxV4L2SetBuf(buf []byte, ws int, index, typ, memory uint32) {
	clear(buf)
	jlxV4L2PutU32(buf, 0, index)
	jlxV4L2PutU32(buf, 4, typ)
	jlxV4L2PutU32(buf, jlxV4L2BufferMemoryOffset(ws), memory)
}

// jlxV4L2BufFields reads what the driver answered for a v4l2_buffer.
func jlxV4L2BufFields(buf []byte, ws int) (index, bytesused, flags, memory, length uint32, offset uint64) {
	index = jlxV4L2U32(buf, 0)
	bytesused = jlxV4L2U32(buf, 8)
	flags = jlxV4L2U32(buf, 12)
	memory = jlxV4L2U32(buf, jlxV4L2BufferMemoryOffset(ws))
	length = jlxV4L2U32(buf, jlxV4L2BufferLengthOffset(ws))
	offset = uint64(jlxV4L2U32(buf, jlxV4L2BufferUnionOffset(ws)))
	return
}

// jlxV4L2Capabilities is the capability set of the device: its own when the
// driver reports device capabilities, else the driver's.
func jlxV4L2Capabilities(buf []byte) uint32 {
	caps := jlxV4L2U32(buf, 84)
	if caps&jlxV4L2CapDeviceCaps != 0 {
		return jlxV4L2U32(buf, 88)
	}
	return caps
}

func jlxV4L2SetReqBufs(buf []byte, count uint32) {
	clear(buf)
	jlxV4L2PutU32(buf, 0, count)
	jlxV4L2PutU32(buf, 4, jlxV4L2TypeVideoCapture)
	jlxV4L2PutU32(buf, 8, jlxV4L2MemMmap)
}

func jlxV4L2ReqBufsCount(buf []byte) uint32 {
	return jlxV4L2U32(buf, 0)
}

// jlxV4L2StreamType fills the int argument of VIDIOC_STREAMON and
// VIDIOC_STREAMOFF.
func jlxV4L2StreamType(buf []byte) {
	clear(buf)
	jlxV4L2PutU32(buf, 0, jlxV4L2TypeVideoCapture)
}

// jlxV4L2FourCC names a pixel format for a failure message.
func jlxV4L2FourCC(v uint32) string {
	return string([]byte{byte(v), byte(v >> 8), byte(v >> 16), byte(v >> 24)})
}
