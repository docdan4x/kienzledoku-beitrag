import Foundation
import Darwin

func networkCIDR(_ address:String,_ mask:String)->String? {
    var ip=in_addr(), bits=in_addr()
    guard inet_pton(AF_INET,address,&ip)==1,inet_pton(AF_INET,mask,&bits)==1 else {return nil}
    let inverse = ~UInt32(bigEndian:bits.s_addr)
    guard inverse & (inverse &+ 1) == 0 else {return nil}
    let base=UInt32(bigEndian:ip.s_addr & bits.s_addr)
    return [24,16,8,0].map{String((base >> $0) & 255)}.joined(separator:".")+"/\(32-inverse.nonzeroBitCount)"
}

func networkSuggestions()->[[String:String]] {
    var head:UnsafeMutablePointer<ifaddrs>?
    guard getifaddrs(&head)==0,let first=head else {return []}
    defer {freeifaddrs(first)}
    func ip(_ a:UnsafeMutablePointer<sockaddr>)->String {
        var n=a.withMemoryRebound(to:sockaddr_in.self,capacity:1){$0.pointee.sin_addr}
        var buffer=[CChar](repeating:0,count:Int(INET_ADDRSTRLEN))
        guard inet_ntop(AF_INET,&n,&buffer,socklen_t(buffer.count)) != nil else {return ""}
        return String(cString:buffer)
    }
    var result=[[String:String]](),seen=Set<String>()
    for ptr in sequence(first:first,next:{$0.pointee.ifa_next}) {
        let i=ptr.pointee
        guard i.ifa_flags & UInt32(IFF_UP) != 0, i.ifa_flags & UInt32(IFF_LOOPBACK)==0,
              let a=i.ifa_addr, a.pointee.sa_family==AF_INET, let mask=i.ifa_netmask else {continue}
        let address=ip(a), name=String(cString:i.ifa_name)
        guard let octet=Int(address.split(separator:".").first ?? ""),octet>0,octet<224,octet != 127,
              !address.hasPrefix("169.254."), let net=networkCIDR(address,ip(mask)),seen.insert(name+"/"+address).inserted else {continue}
        result.append(["interface":name,"address":address,"network":net])
    }
    func rank(_ row:[String:String])->String {
        let name=row["interface"] ?? ""
        return (name.hasPrefix("en") ? "0":"1")+name+"/"+(row["address"] ?? "")
    }
    return result.sorted{rank($0)<rank($1)}
}
