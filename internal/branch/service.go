package branch

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ValidationError dikembalikan untuk input yang tidak sah (HTTP 400).
type ValidationError string

func (e ValidationError) Error() string { return string(e) }

const (
	maxNameLen    = 200
	maxAddressLen = 500
)

var codeRe = regexp.MustCompile(`^[A-Z0-9._-]{1,20}$`)

// Service memegang validasi input; penyimpanan ada di Store.
type Service struct{ store *Store }

func NewService(store *Store) *Service { return &Service{store: store} }

func validCode(code string) (string, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	if !codeRe.MatchString(code) {
		return "", ValidationError("kode 1-20 karakter: huruf, angka, titik, garis bawah, atau strip")
	}
	return code, nil
}

func validName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxNameLen || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return "", ValidationError("nama wajib diisi, maksimal 200 karakter")
	}
	return name, nil
}

func validAddress(address string) (string, error) {
	address = strings.TrimSpace(address)
	if utf8.RuneCountInString(address) > maxAddressLen {
		return "", ValidationError("alamat maksimal 500 karakter")
	}
	return address, nil
}

// NewBranch adalah input pembuatan cabang.
type NewBranch struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Address string `json:"address"`
}

// BranchPatch adalah perubahan parsial profil cabang; field nil tidak diubah. Kode tidak bisa diganti.
type BranchPatch struct {
	Name    *string `json:"name"`
	Address *string `json:"address"`
}

// NewRegister adalah input pembuatan mesin kasir.
type NewRegister struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// RegisterPatch adalah perubahan mesin kasir. Kode tidak bisa diganti.
type RegisterPatch struct {
	Name *string `json:"name"`
}

func (s *Service) Branches(onlyID int64) ([]Branch, error) { return s.store.Branches(onlyID) }
func (s *Service) Branch(id int64) (Branch, error)         { return s.store.Branch(id) }

func (s *Service) CreateBranch(in NewBranch) (Branch, error) {
	code, err := validCode(in.Code)
	if err != nil {
		return Branch{}, err
	}
	name, err := validName(in.Name)
	if err != nil {
		return Branch{}, err
	}
	address, err := validAddress(in.Address)
	if err != nil {
		return Branch{}, err
	}
	return s.store.CreateBranch(Branch{Code: code, Name: name, Address: address})
}

func (s *Service) UpdateBranch(id int64, p BranchPatch) (Branch, error) {
	if p.Name == nil && p.Address == nil {
		return Branch{}, ValidationError("isi name dan/atau address")
	}
	var name, address *string
	if p.Name != nil {
		n, err := validName(*p.Name)
		if err != nil {
			return Branch{}, err
		}
		name = &n
	}
	if p.Address != nil {
		a, err := validAddress(*p.Address)
		if err != nil {
			return Branch{}, err
		}
		address = &a
	}
	return s.store.UpdateBranch(id, name, address)
}

func (s *Service) SetBranchActive(id int64, active bool) error {
	return s.store.SetBranchActive(id, active)
}

func (s *Service) Registers(branchID int64) ([]Register, error) { return s.store.Registers(branchID) }
func (s *Service) Register(id int64) (Register, error)          { return s.store.Register(id) }

func (s *Service) CreateRegister(branchID int64, in NewRegister) (Register, error) {
	code, err := validCode(in.Code)
	if err != nil {
		return Register{}, err
	}
	name, err := validName(in.Name)
	if err != nil {
		return Register{}, err
	}
	return s.store.CreateRegister(branchID, code, name)
}

func (s *Service) UpdateRegister(id int64, p RegisterPatch) (Register, error) {
	if p.Name == nil {
		return Register{}, ValidationError("isi name")
	}
	name, err := validName(*p.Name)
	if err != nil {
		return Register{}, err
	}
	return s.store.UpdateRegister(id, name)
}

func (s *Service) SetRegisterActive(id int64, active bool) error {
	return s.store.SetRegisterActive(id, active)
}
