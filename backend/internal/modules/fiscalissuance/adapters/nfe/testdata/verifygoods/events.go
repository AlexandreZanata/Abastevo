package verifygoods

// eventRoots follows the MOC tables read on 2026-12-29. Field order, literals
// and grouping are local. Only the referenced types are official.
// TMod of this package lists 55 alone, while MOC field DP10 lists 55 and 65.
const eventRoots = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns="http://www.portalfiscal.inf.br/nfe" xmlns:ds="http://www.w3.org/2000/09/xmldsig#"
 targetNamespace="http://www.portalfiscal.inf.br/nfe" elementFormDefault="qualified">
 <xs:import namespace="http://www.w3.org/2000/09/xmldsig#" schemaLocation="xmldsig-core-schema_v1.01.xsd"/>
 <xs:include schemaLocation="tiposBasico_v1.03.xsd"/>
 <xs:simpleType name="LocalLetter"><xs:restriction base="TString"><xs:minLength value="15"/><xs:maxLength value="1000"/></xs:restriction></xs:simpleType>
 <xs:simpleType name="LocalModel"><xs:restriction base="xs:string"><xs:enumeration value="55"/><xs:enumeration value="65"/></xs:restriction></xs:simpleType>
 <xs:complexType name="LocalEvent"><xs:sequence>
  <xs:element name="infEvento"><xs:complexType><xs:sequence>
   <xs:element name="cOrgao" type="TCOrgaoIBGE"/><xs:element name="tpAmb" type="TAmb"/><xs:element name="CNPJ" type="TCnpj"/>
   <xs:element name="chNFe" type="TChNFe"/><xs:element name="dhEvento" type="TDateTimeUTC"/>
   <xs:element name="tpEvento"><xs:simpleType><xs:restriction base="xs:string"><xs:pattern value="11011[012]"/></xs:restriction></xs:simpleType></xs:element>
   <xs:element name="nSeqEvento"><xs:simpleType><xs:restriction base="xs:string"><xs:pattern value="[1-9]|1[0-9]|20"/></xs:restriction></xs:simpleType></xs:element>
   <xs:element name="verEvento" fixed="1.00" type="xs:string"/>
   <xs:element name="detEvento"><xs:complexType><xs:sequence>
    <xs:element name="descEvento" type="TString"/>
    <xs:choice>
     <xs:sequence><xs:element name="nProt" type="TProt"/><xs:element name="xJust" type="TJust"/></xs:sequence>
     <xs:sequence><xs:element name="xCorrecao" type="LocalLetter"/><xs:element name="xCondUso" type="TString"/></xs:sequence>
     <xs:sequence><xs:element name="cOrgaoAutor" type="TCodUfIBGE"/><xs:element name="tpAutor" fixed="1" type="xs:string"/><xs:element name="verAplic" type="TVerAplic"/>
      <xs:element name="nProt" type="TProt"/><xs:element name="xJust" type="TJust"/><xs:element name="chNFeRef" type="TChNFe"/></xs:sequence>
    </xs:choice></xs:sequence><xs:attribute name="versao" use="required" fixed="1.00"/></xs:complexType></xs:element>
  </xs:sequence><xs:attribute name="Id" type="TidEvento" use="required"/></xs:complexType></xs:element>
  <xs:element ref="ds:Signature"/>
 </xs:sequence><xs:attribute name="versao" use="required" fixed="1.00"/></xs:complexType>
 <xs:element name="evento" type="LocalEvent"/>
 <xs:element name="envEvento"><xs:complexType><xs:sequence>
  <xs:element name="idLote"><xs:simpleType><xs:restriction base="xs:string"><xs:pattern value="[0-9]{1,15}"/></xs:restriction></xs:simpleType></xs:element>
  <xs:element name="evento" type="LocalEvent" maxOccurs="20"/>
 </xs:sequence><xs:attribute name="versao" use="required" fixed="1.00"/></xs:complexType></xs:element>
 <xs:element name="inutNFe"><xs:complexType><xs:sequence>
  <xs:element name="infInut"><xs:complexType><xs:sequence>
   <xs:element name="tpAmb" type="TAmb"/><xs:element name="xServ" fixed="INUTILIZAR" type="TServ"/><xs:element name="cUF" type="TCodUfIBGE"/>
   <xs:element name="ano" type="Tano"/><xs:element name="CNPJ" type="TCnpj"/><xs:element name="mod" type="LocalModel"/><xs:element name="serie" type="TSerie"/>
   <xs:element name="nNFIni" type="TNF"/><xs:element name="nNFFin" type="TNF"/><xs:element name="xJust" type="TJust"/>
  </xs:sequence><xs:attribute name="Id" use="required"><xs:simpleType><xs:restriction base="xs:ID"><xs:pattern value="ID[0-9]{4}[0-9A-Z]{12}[0-9]{25}"/></xs:restriction></xs:simpleType></xs:attribute></xs:complexType></xs:element>
  <xs:element ref="ds:Signature"/>
 </xs:sequence><xs:attribute name="versao" use="required" fixed="4.00"/></xs:complexType></xs:element>
</xs:schema>`
