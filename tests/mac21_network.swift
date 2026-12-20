import Foundation
@main struct NetworkCheck {
    static func main() {
        for (addr,mask,expected) in [("10.21.15.7","255.255.254.0","10.21.14.0/23"),("10.1.1.1","255.0.0.0","10.0.0.0/8"),("172.16.0.2","255.255.255.255","172.16.0.2/32"),("192.168.3.8","255.255.255.0","192.168.3.0/24")] {
            precondition(networkCIDR(addr,mask)==expected)
        }
        precondition(networkCIDR("10.1.2.3","255.0.255.0")==nil)
        precondition(networkCIDR("10.1.2.256","255.0.0.0")==nil)
        precondition(networkSuggestions().allSatisfy{!$0["address"]!.hasPrefix("127.")})
        print("PASS IPv4 and network mask")
    }
}
