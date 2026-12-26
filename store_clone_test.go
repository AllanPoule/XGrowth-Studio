package main

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
	"time"
)

var timeType = reflect.TypeOf(time.Time{})

// populateValue remplit récursivement tous les champs exportés d'une valeur
// (pointeurs, tranches, cartes, structures, primitives, time.Time) afin qu'un
// nouveau champ ajouté à Data soit automatiquement couvert par le test.
func populateValue(v reflect.Value, seq *int) {
	if !v.CanSet() {
		return
	}
	t := v.Type()
	if t == timeType {
		*seq++
		v.Set(reflect.ValueOf(time.Date(2026, 11, 18, 8, 0, *seq, 0, time.UTC)))
		return
	}
	switch v.Kind() {
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		*seq++
		v.SetInt(int64(*seq))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		*seq++
		v.SetUint(uint64(*seq))
	case reflect.Float32, reflect.Float64:
		*seq++
		v.SetFloat(float64(*seq) + 0.25)
	case reflect.String:
		*seq++
		v.SetString(fmt.Sprintf("val_%d", *seq))
	case reflect.Pointer:
		elem := reflect.New(t.Elem())
		populateValue(elem.Elem(), seq)
		v.Set(elem)
	case reflect.Slice:
		s := reflect.MakeSlice(t, 2, 2)
		for i := 0; i < s.Len(); i++ {
			populateValue(s.Index(i), seq)
		}
		v.Set(s)
	case reflect.Map:
		m := reflect.MakeMapWithSize(t, 2)
		for i := 0; i < 2; i++ {
			k := reflect.New(t.Key()).Elem()
			populateValue(k, seq)
			val := reflect.New(t.Elem()).Elem()
			populateValue(val, seq)
			m.SetMapIndex(k, val)
		}
		v.Set(m)
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if t.Field(i).IsExported() {
				populateValue(v.Field(i), seq)
			}
		}
	default:
		panic(fmt.Sprintf("type non géré dans populateValue : %s (%s)", t, v.Kind()))
	}
}

func clearJSONIgnored(v reflect.Value) {
	if !v.IsValid() {
		return
	}
	t := v.Type()
	if t == timeType {
		return
	}
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			clearJSONIgnored(v.Elem())
		}
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			clearJSONIgnored(v.Index(i))
		}
	case reflect.Map:
		for _, k := range v.MapKeys() {
			mv := v.MapIndex(k)
			if mv.Kind() == reflect.Pointer {
				clearJSONIgnored(mv)
			}
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			sf := t.Field(i)
			if !sf.IsExported() {
				continue
			}
			fv := v.Field(i)
			if sf.Tag.Get("json") == "-" && fv.CanSet() {
				fv.Set(reflect.Zero(fv.Type()))
				continue
			}
			clearJSONIgnored(fv)
		}
	}
}

func assertNoSharedMemory(t *testing.T, path string, a, b reflect.Value) {
	t.Helper()
	if !a.IsValid() || !b.IsValid() {
		return
	}
	typ := a.Type()
	if typ == timeType {
		return
	}
	switch a.Kind() {
	case reflect.Pointer:
		if a.IsNil() && b.IsNil() {
			return
		}
		if a.IsNil() != b.IsNil() {
			t.Fatalf("%s : nil mismatch", path)
		}
		if a.Pointer() == b.Pointer() {
			t.Fatalf("%s : pointeur partagé (%#x)", path, a.Pointer())
		}
		assertNoSharedMemory(t, "*"+path, a.Elem(), b.Elem())
	case reflect.Slice:
		if a.IsNil() && b.IsNil() {
			return
		}
		if a.Len() != b.Len() {
			t.Fatalf("%s : longueur différente (%d vs %d)", path, a.Len(), b.Len())
		}
		if a.Len() > 0 && a.Pointer() == b.Pointer() {
			t.Fatalf("%s : tableau sous-jacent de tranche partagé (%#x)", path, a.Pointer())
		}
		for i := 0; i < a.Len(); i++ {
			assertNoSharedMemory(t, fmt.Sprintf("%s[%d]", path, i), a.Index(i), b.Index(i))
		}
	case reflect.Map:
		if a.IsNil() && b.IsNil() {
			return
		}
		if a.Len() != b.Len() {
			t.Fatalf("%s : taille de carte différente (%d vs %d)", path, a.Len(), b.Len())
		}
		if a.Pointer() == b.Pointer() {
			t.Fatalf("%s : carte partagée (%#x)", path, a.Pointer())
		}
		for _, k := range a.MapKeys() {
			bv := b.MapIndex(k)
			if !bv.IsValid() {
				t.Fatalf("%s[%v] : clé absente du clone", path, k.Interface())
			}
			assertNoSharedMemory(t, fmt.Sprintf("%s[%v]", path, k.Interface()), a.MapIndex(k), bv)
		}
	case reflect.Struct:
		for i := 0; i < a.NumField(); i++ {
			sf := typ.Field(i)
			if !sf.IsExported() {
				continue
			}
			assertNoSharedMemory(t, path+"."+sf.Name, a.Field(i), b.Field(i))
		}
	}
}

func TestDataCloneCompleteness(t *testing.T) {
	if (*Data)(nil).Clone() != nil {
		t.Fatal("nil.Clone() doit renvoyer nil")
	}
	empty := (&Data{}).Clone()
	if empty == nil || !reflect.DeepEqual(empty, &Data{}) {
		t.Fatalf("copie d'un Data vide : %+v", empty)
	}

	orig := &Data{}
	seq := 0
	populateValue(reflect.ValueOf(orig).Elem(), &seq)

	cloned := orig.Clone()
	if !reflect.DeepEqual(orig, cloned) {
		t.Fatal("Data.Clone() diffère de l'original")
	}

	// Aucun pointeur, tranche ou carte ne doit être partagé.
	assertNoSharedMemory(t, "Data", reflect.ValueOf(orig), reflect.ValueOf(cloned))

	// Égalité avec un aller-retour JSON (hors champs json:"-").
	raw, err := json.Marshal(orig)
	if err != nil {
		t.Fatal(err)
	}
	fromJSON := &Data{}
	if err := json.Unmarshal(raw, fromJSON); err != nil {
		t.Fatal(err)
	}
	clonedForJSON := cloned.Clone()
	clearJSONIgnored(reflect.ValueOf(clonedForJSON))
	if !reflect.DeepEqual(fromJSON, clonedForJSON) {
		b1, _ := json.MarshalIndent(fromJSON, "", "  ")
		b2, _ := json.MarshalIndent(clonedForJSON, "", "  ")
		t.Fatalf("Data.Clone() diffère de l'aller-retour JSON :\nJSON:\n%s\nClone:\n%s", b1, b2)
	}

	// Muter le clone ne doit pas toucher l'original.
	origBefore, _ := json.Marshal(orig)
	cloned.Accounts[0].Slots[0] = "mutated"
	cloned.Accounts[0].Sources.Reddit.Subs[0] = "mutated"
	*cloned.Accounts[0].Sources.Reddit.Warmup = false
	*cloned.Accounts[0].Timing.Jitter = 999
	cloned.Posts[0].Metrics.Likes = 999999
	cloned.Posts[0].Reddit.ChildNames[0] = "mutated"
	cloned.Campaigns[0].Pains[0].Searches[0] = "mutated"
	for k, v := range cloned.InboxState {
		v.Day = "mutated"
		for pk := range v.PostAt {
			v.PostAt[pk] = time.Time{}
		}
		cloned.InboxState[k] = v
	}
	for k, v := range cloned.Settings.PerfState {
		v.Failures = 999
		cloned.Settings.PerfState[k] = v
	}
	origAfter, _ := json.Marshal(orig)
	if string(origBefore) != string(origAfter) {
		t.Fatal("la mutation du clone a modifié l'original")
	}
	if orig.Posts[0].Reddit.ChildNames[0] == "mutated" {
		t.Fatal("la mutation de Reddit.ChildNames a modifié l'original")
	}

	// Éléments nil dans les tranches et cartes de pointeurs.
	withNils := &Data{
		Accounts:   []*Account{nil},
		Posts:      []*Post{nil},
		InboxState: map[string]*InboxState{"main": nil},
	}
	nilClone := withNils.Clone()
	if len(nilClone.Accounts) != 1 || nilClone.Accounts[0] != nil || nilClone.InboxState["main"] != nil {
		t.Fatalf("clonage avec éléments nil : %+v", nilClone)
	}
}
