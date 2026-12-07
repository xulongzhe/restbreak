package sound

import (
	"encoding/binary"
	"testing"
)

func TestWAVHeaderIsValid(t *testing.T) {
	data := Countdown(5)
	if len(data) < 44 {
		t.Fatalf("数据太短，连文件头都不够：%d 字节", len(data))
	}
	if string(data[0:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		t.Fatalf("RIFF/WAVE 标识不对：%q %q", data[0:4], data[8:12])
	}
	if string(data[12:16]) != "fmt " || string(data[36:40]) != "data" {
		t.Fatalf("fmt/data 块标识不对：%q %q", data[12:16], data[36:40])
	}
	le := binary.LittleEndian
	if riffSize := le.Uint32(data[4:]); int(riffSize) != len(data)-8 {
		t.Fatalf("RIFF 长度字段应该是 %d，实际 %d", len(data)-8, riffSize)
	}
	if dataLen := le.Uint32(data[40:]); int(dataLen) != len(data)-44 {
		t.Fatalf("data 长度字段应该是 %d，实际 %d", len(data)-44, dataLen)
	}
	if format := le.Uint16(data[20:]); format != 1 {
		t.Fatalf("应该是无压缩 PCM（1），实际 %d", format)
	}
	if ch := le.Uint16(data[22:]); ch != 1 {
		t.Fatalf("应该是单声道（1），实际 %d", ch)
	}
	if sr := le.Uint32(data[24:]); sr != sampleRate {
		t.Fatalf("采样率应该是 %d，实际 %d", sampleRate, sr)
	}
	if bits := le.Uint16(data[34:]); bits != 16 {
		t.Fatalf("位深应该是 16，实际 %d", bits)
	}
	if byteRate := le.Uint32(data[28:]); int(byteRate) != sampleRate*2 {
		t.Fatalf("每秒字节数应该是 %d，实际 %d", sampleRate*2, byteRate)
	}
}

func TestCountdownDuration(t *testing.T) {
	// 90 毫秒 + 6 毫秒渐入渐出仍在窗口内，按 44100 采样率算约 3969 个采样。
	n := (len(Countdown(5)) - 44) / 2
	want := sampleRate * 90 / 1000
	if n != want {
		t.Fatalf("普通倒计时音应该是 %d 个采样，实际 %d", want, n)
	}
	// 最后一秒换成更长更高的音。
	final := (len(Countdown(1)) - 44) / 2
	if final != sampleRate*130/1000 {
		t.Fatalf("最后一秒的提示音应该是 %d 个采样，实际 %d", sampleRate*130/1000, final)
	}
}

func TestUnlockIsTwoNotes(t *testing.T) {
	n := (len(Unlock()) - 44) / 2
	want := sampleRate*110/1000 + sampleRate*25/1000 + sampleRate*150/1000
	if n != want {
		t.Fatalf("解锁音应该是 %d 个采样，实际 %d", want, n)
	}
}

func TestNoClippingAndNoSilence(t *testing.T) {
	data := Unlock()
	le := binary.LittleEndian
	var peak int16
	for i := 44; i+1 < len(data); i += 2 {
		v := int16(le.Uint16(data[i:]))
		if v > peak {
			peak = v
		}
		if v < -peak {
			peak = -v
		}
	}
	if peak == 0 {
		t.Fatal("生成的音频全是静音，喇叭不会响")
	}
	if peak >= 32767 {
		t.Fatalf("音量顶到上限会失真，实测峰值 %d", peak)
	}
}

func TestToneStartsAndEndsNearZero(t *testing.T) {
	// 渐入渐出没写对的话，开头结尾会有突变，听起来是「啪」的爆音。
	s := tone(880, 100)
	if s[0] > 200 || s[0] < -200 {
		t.Fatalf("开头应该接近 0，实际 %d", s[0])
	}
	last := s[len(s)-1]
	if last > 200 || last < -200 {
		t.Fatalf("结尾应该接近 0，实际 %d", last)
	}
}
