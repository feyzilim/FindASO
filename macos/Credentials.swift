import Foundation
import Security

enum Credentials {
    enum Failure: Error { case unavailable }
    static func get(new: Bool, testing: Bool) throws -> String {
        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: Bundle.main.bundleIdentifier!,
            kSecAttrAccount as String: "PostgreSQL-v1",
            kSecAttrSynchronizable as String: false
        ]
        if !testing {
            var lookup = query
            lookup[kSecReturnData as String] = true
            var result: CFTypeRef?
            let status = SecItemCopyMatching(lookup as CFDictionary, &result)
            if status == errSecSuccess, let data = result as? Data, data.count == 64 {
                return encode(data)
            }
            guard new && status == errSecItemNotFound else { throw Failure.unavailable }
        }
        var bytes = [UInt8](repeating: 0, count: 64)
        guard SecRandomCopyBytes(kSecRandomDefault, 64, &bytes) == errSecSuccess else {
            throw Failure.unavailable
        }
        let data = Data(bytes)
        if !testing {
            var attributes = query
            attributes[kSecValueData as String] = data
            attributes[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
            guard SecItemAdd(attributes as CFDictionary, nil) == errSecSuccess else {
                throw Failure.unavailable
            }
        }
        return encode(data)
    }

    private static func encode(_ data: Data) -> String {
        data.map { String(format: "%02x", $0) }.joined()
    }
}
