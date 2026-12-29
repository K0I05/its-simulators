package plantsim

import (
	"encoding/binary"
	"fmt"
	"math"
)

// Order is how a controller's protocol orders the bytes of a value of 32 bits.
type Order int

const (
	Big     Order = iota // most significant byte first
	Little               // least significant byte first
	Swapped              // words with the most significant byte first, but the low word first
)

func (o Order) put16(b []byte, v uint16) {
	if o == Little {
		binary.LittleEndian.PutUint16(b, v)
	} else {
		binary.BigEndian.PutUint16(b, v)
	}
}

func (o Order) take16(b []byte) uint16 {
	if o == Little {
		return binary.LittleEndian.Uint16(b)
	}
	return binary.BigEndian.Uint16(b)
}

func (o Order) put32(b []byte, v uint32) {
	if o == Big {
		o.put16(b, uint16(v>>16))
		o.put16(b[2:], uint16(v))
	} else {
		o.put16(b, uint16(v))
		o.put16(b[2:], uint16(v>>16))
	}
}

func (o Order) take32(b []byte) uint32 {
	first, second := uint32(o.take16(b)), uint32(o.take16(b[2:]))
	if o == Big {
		return first<<16 | second
	}
	return second<<16 | first
}

func (o Order) put64(b []byte, v uint64) {
	if o == Big {
		o.put32(b, uint32(v>>32))
		o.put32(b[4:], uint32(v))
	} else {
		o.put32(b, uint32(v))
		o.put32(b[4:], uint32(v>>32))
	}
}

func (o Order) take64(b []byte) uint64 {
	first, second := uint64(o.take32(b)), uint64(o.take32(b[4:]))
	if o == Big {
		return first<<32 | second
	}
	return second<<32 | first
}

// Text is how a controller stores a string.
type Text int

const (
	Counted     Text = iota // a byte with the room, a byte with the length, the characters
	Plain                   // the characters, then zeros
	PlainTurned             // the same, with the two bytes of each word exchanged
	Logix                   // 4 bytes with the length, room for 82 characters, 2 bytes unused
)

// Slot says where a value is in an area. Its address is what an engineer
// calls the place, such as DB1.DBD0.
type Slot struct {
	Var     Var
	Area    *Area
	Offset  int // bytes
	Bit     int // of that byte, for a Bool
	Address string
}

// Area is a part of the controller's memory as its protocol shows it. What
// has no slot keeps what was last written there.
type Area struct {
	Name  string
	Data  []byte
	order Order
	text  Text
	slots []*Slot
}

func NewArea(name string, size int, o Order, t Text) *Area {
	return &Area{Name: name, Data: make([]byte, size), order: o, text: t}
}

// Add puts a value into the area.
func (a *Area) Add(v Var, offset, bit int, address string) *Slot {
	s := &Slot{v, a, offset, bit, address}
	if offset+s.size() > len(a.Data) {
		panic(fmt.Sprintf("%s doesn't fit into %s", v.Name, a.Name))
	}
	a.slots = append(a.slots, s)
	return s
}

// Size is how many bytes the value takes.
func (s *Slot) Size() int { return s.size() }

func (s *Slot) size() int {
	switch s.Var.Type {
	case Bool:
		return 1
	case Int, Word:
		return 2 * s.Var.Len
	case Lreal:
		return 8 * s.Var.Len
	case String:
		switch s.Area.text {
		case Counted:
			return StringLen + 2
		case Logix:
			return 88
		}
		return StringLen
	}
	return 4 * s.Var.Len
}

// Fill brings the area up to date with the program. Call it before reading,
// and before writing to a part of it.
func (a *Area) Fill() {
	for _, s := range a.slots {
		b := a.Data[s.Offset:]
		for i := range s.Var.Len {
			switch v := s.Var.Ref(i).(type) {
			case *bool:
				b[0] &^= 1 << s.Bit
				if *v {
					b[0] |= 1 << s.Bit
				}
			case *int16:
				a.order.put16(b[2*i:], uint16(*v))
			case *int32:
				a.order.put32(b[4*i:], uint32(*v))
			case *float32:
				a.order.put32(b[4*i:], math.Float32bits(*v))
			case *uint16:
				a.order.put16(b[2*i:], *v)
			case *uint32:
				a.order.put32(b[4*i:], *v)
			case *float64:
				a.order.put64(b[8*i:], math.Float64bits(*v))
			case *string:
				a.putString(b, *v)
			}
		}
	}
}

func (a *Area) putString(b []byte, s string) {
	s = s[:min(len(s), StringLen)]
	if a.text == Logix {
		a.order.put32(b, uint32(len(s)))
		b = b[4:]
	}
	if a.text == Counted {
		b[0], b[1] = StringLen, byte(len(s))
		b = b[2:]
	}
	clear(b[:StringLen])
	copy(b, s)
	if a.text == PlainTurned {
		turn(b[:StringLen])
	}
}

func (a *Area) takeString(b []byte) string {
	if a.text == Logix {
		return string(b[4 : 4+min(a.order.take32(b), StringLen)])
	}
	if a.text == Counted {
		return string(b[2 : 2+min(int(b[1]), StringLen)])
	}
	c := append([]byte(nil), b[:StringLen]...)
	if a.text == PlainTurned {
		turn(c)
	}
	for i, ch := range c {
		if ch == 0 {
			return string(c[:i])
		}
	}
	return string(c)
}

func turn(b []byte) {
	for i := 0; i+1 < len(b); i += 2 {
		b[i], b[i+1] = b[i+1], b[i]
	}
}

// Take gives the program what was written to the n bytes from offset on.
func (a *Area) Take(offset, n int) {
	for _, s := range a.slots {
		if offset >= s.Offset+s.size() || offset+n <= s.Offset {
			continue
		}
		b := a.Data[s.Offset:]
		for i := range s.Var.Len {
			switch v := s.Var.Ref(i).(type) {
			case *bool:
				*v = b[0]&(1<<s.Bit) != 0
			case *int16:
				*v = int16(a.order.take16(b[2*i:]))
			case *int32:
				*v = int32(a.order.take32(b[4*i:]))
			case *float32:
				*v = math.Float32frombits(a.order.take32(b[4*i:]))
			case *uint16:
				*v = a.order.take16(b[2*i:])
			case *uint32:
				*v = a.order.take32(b[4*i:])
			case *float64:
				*v = math.Float64frombits(a.order.take64(b[8*i:]))
			case *string:
				*v = a.takeString(b)
			}
		}
	}
}

// Within says whether the n bytes from offset on exist.
func (a *Area) Within(offset, n int) bool {
	return offset >= 0 && n >= 0 && offset <= len(a.Data) && n <= len(a.Data)-offset
}

// GetBit and SetBit see the area as bits, the lowest of each byte first.
func (a *Area) GetBit(n int) bool { return a.Data[n/8]&(1<<(n%8)) != 0 }

func (a *Area) SetBit(n int, on bool) {
	a.Data[n/8] &^= 1 << (n % 8)
	if on {
		a.Data[n/8] |= 1 << (n % 8)
	}
}

// Names lists the values that the n bytes from offset on touch, for the log.
func (a *Area) Names(offset, n int) string {
	return a.names(offset, n, -1)
}

// BitName names the value in one bit.
func (a *Area) BitName(offset, bit int) string { return a.names(offset, 1, bit) }

func (a *Area) names(offset, n, bit int) string {
	out, count := "", 0
	for _, s := range a.slots {
		if offset >= s.Offset+s.size() || offset+n <= s.Offset || bit >= 0 && s.Var.Type == Bool && s.Bit != bit {
			continue
		}
		if count++; count > 6 {
			continue
		}
		if out != "" {
			out += ", "
		}
		out += s.Var.Name
	}
	if count > 6 {
		out += fmt.Sprintf(" and %d more", count-6)
	}
	return out
}
