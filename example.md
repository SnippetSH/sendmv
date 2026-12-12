### receiver
```go
cert, _ := tls.LoadX509KeyPair("cert.pem", "key.pem")
cfg := &tls.Config{
    Certificates: []tls.Certificate{cert},
    MinVersion: tls.VersionTLS13,
}

ln, _ := tls.Listen("tcp", ":9000", cfg)
conn, _ := ln.Accept()              // 송신 측 연결 수락
defer conn.Close()

r := bufio.NewReader(conn)
name, _ := r.ReadString('\n')        // 헤더: 파일명 한 줄
name = filepath.Base(strings.TrimSpace(name)) // 경로 조작(../) 방지

f, _ := os.Create(name)
defer f.Close()
io.Copy(f, r) // 남은 바이트 전부 = 파일 본문, 연결이 닫히면(EOF) 종료
```

### sender
```go
// 수신 기기 인증서의 SHA-256 지문 (콜론 제거한 hex)
const pinned = "3f9a...c21e"
cfg := &tls.Config{
    MinVersion:         tls.VersionTLS13,
    InsecureSkipVerify: true, // CA 체인 검증은 끄고,
    VerifyConnection: func(cs tls.ConnectionState) error {
        // 대신 인증서 지문을 직접 비교해서 상대를 확인
        sum := sha256.Sum256(cs.PeerCertificates[0].Raw)
        if hex.EncodeToString(sum[:]) != pinned {
            return errors.New("인증서 지문 불일치: 중간자 공격 가능성")
        }
        return nil
    },
}

f, _ := os.Open("photo.jpg")
defer f.Close()

conn, _ := tls.Dial("tcp", "192.168.0.23:9000", cfg) // tls.Dial
defer conn.Close()

fmt.Fprintf(conn, "%s\n", filepath.Base(f.Name())) // 헤더: 파일명 먼저 전송
io.Copy(conn, f) // 파일 본문 스트리밍 (내부 버퍼로 대용량도 메모리 부담 없음)
```

