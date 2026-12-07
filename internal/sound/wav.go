// Package sound 现场合成提示音。
//
// 不塞 wav 资源文件的原因：只需要两声「嘀」，用几百字节的数学运算就能生成，
// 省得往仓库里放二进制，也方便改音高。这里只产出 WAV 字节，不负责播放，
// 所以能在任何平台上被测试。
package sound

import (
	"encoding/binary"
	"math"
)

const (
	sampleRate = 44100
	// 音量放在 0.22：够听清，又不会在安静办公室里吓人一跳。
	amplitude = 0.22
	// 起音和收尾各留 6 毫秒渐入渐出，否则扬声器会有「咔」的爆音。
	fadeMs = 6
)

// Countdown 返回锁屏倒计时用的那一声「嘀」。
// secondsLeft 是还剩几秒，最后一秒换成更高的音，让人知道马上要锁了。
func Countdown(secondsLeft int) []byte {
	freq := 880.0
	ms := 90
	if secondsLeft <= 1 {
		freq = 1245.0
		ms = 130
	}
	return wav(tone(freq, ms))
}

// Unlock 返回休息结束、解冻界面时的一声轻响：两个上行音，听起来像「好了」。
func Unlock() []byte {
	samples := concat(
		tone(784, 110),
		silence(25),
		tone(1046, 150),
	)
	return wav(samples)
}

// tone 生成一段正弦波。
func tone(freq float64, ms int) []int16 {
	n := sampleRate * ms / 1000
	out := make([]int16, n)
	fade := sampleRate * fadeMs / 1000
	for i := 0; i < n; i++ {
		v := math.Sin(2 * math.Pi * freq * float64(i) / sampleRate)
		env := 1.0
		if i < fade {
			env = float64(i) / float64(fade)
		} else if i > n-fade {
			env = float64(n-i) / float64(fade)
		}
		out[i] = int16(v * env * amplitude * math.MaxInt16)
	}
	return out
}

func silence(ms int) []int16 {
	return make([]int16, sampleRate*ms/1000)
}

func concat(parts ...[]int16) []int16 {
	total := 0
	for _, p := range parts {
		total += len(p)
	}
	out := make([]int16, 0, total)
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// wav 把采样封装成标准 WAV 文件字节流（16 位单声道 PCM）。
func wav(samples []int16) []byte {
	dataLen := len(samples) * 2
	buf := make([]byte, 44+dataLen)
	le := binary.LittleEndian
	copy(buf[0:], "RIFF")
	le.PutUint32(buf[4:], uint32(36+dataLen))
	copy(buf[8:], "WAVE")
	copy(buf[12:], "fmt ")
	le.PutUint32(buf[16:], 16)             // fmt 块长度
	le.PutUint16(buf[20:], 1)              // 1 = 无压缩 PCM
	le.PutUint16(buf[22:], 1)              // 单声道
	le.PutUint32(buf[24:], sampleRate)     // 采样率
	le.PutUint32(buf[28:], sampleRate*1*2) // 每秒字节数
	le.PutUint16(buf[32:], 2)              // 每帧字节数
	le.PutUint16(buf[34:], 16)             // 位深
	copy(buf[36:], "data")
	le.PutUint32(buf[40:], uint32(dataLen))
	for i, s := range samples {
		le.PutUint16(buf[44+i*2:], uint16(s))
	}
	return buf
}
