package conformance

import "testing"

func TestWireSourceWindowsDriveSpelling(t *testing.T) {
	const absolute = `C:\Users\runneradmin\workspace\test.fql`
	const lowerDrive = `c:\Users\runneradmin\workspace\test.fql`
	const differentFile = `c:\Users\runneradmin\workspace\Test.fql`
	if wireSourceKey(absolute, "windows") != wireSourceKey(lowerDrive, "windows") {
		t.Fatal("the same Windows path failed to correlate with its Wire compile event")
	}
	if wireSourceKey(absolute, "windows") == wireSourceKey(differentFile, "windows") {
		t.Fatal("the matcher changed casing beyond the drive letter")
	}
	if wireSourceKey(absolute, "linux") == wireSourceKey(lowerDrive, "linux") {
		t.Fatal("the matcher changed a case-sensitive path on a Unix host")
	}
}
